package db

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// filesBaseline records relative path → size/mtime for incremental selection.
type filesBaseline struct {
	Root      string                `json:"root"`
	UpdatedAt time.Time             `json:"updated_at"`
	Files     map[string]fileMeta   `json:"files"`
}

type fileMeta struct {
	Size  int64 `json:"size"`
	Mtime int64 `json:"mtime"` // unix seconds
}

func filesBaselinePath(workDir string) string {
	return filepath.Join(workDir, "files-baseline.json")
}

func loadFilesBaseline(workDir string) (filesBaseline, error) {
	var b filesBaseline
	p := filesBaselinePath(workDir)
	raw, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return filesBaseline{Files: map[string]fileMeta{}}, nil
		}
		return b, err
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		return b, err
	}
	if b.Files == nil {
		b.Files = map[string]fileMeta{}
	}
	return b, nil
}

func saveFilesBaseline(workDir, root string, files map[string]fileMeta) error {
	_ = os.MkdirAll(workDir, 0o755)
	b := filesBaseline{
		Root:      root,
		UpdatedAt: time.Now().UTC(),
		Files:     files,
	}
	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filesBaselinePath(workDir), raw, 0o644)
}

// scanFilesTree walks root and returns relative path → meta (dirs omitted).
func scanFilesTree(root string) (map[string]fileMeta, error) {
	out := map[string]fileMeta{}
	st, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		out[filepath.Base(root)] = fileMeta{Size: st.Size(), Mtime: st.ModTime().Unix()}
		return out, nil
	}
	err = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		out[rel] = fileMeta{Size: info.Size(), Mtime: info.ModTime().Unix()}
		return nil
	})
	return out, err
}

func changedSince(current, baseline map[string]fileMeta) []string {
	var changed []string
	for rel, meta := range current {
		prev, ok := baseline[rel]
		if !ok || prev.Size != meta.Size || prev.Mtime != meta.Mtime {
			changed = append(changed, rel)
		}
	}
	return changed
}

// dumpFilesIncremental packs only files changed since the last full baseline.
// If no baseline exists, falls back to a full files dump (and writes baseline).
func dumpFilesIncremental(workDir, name, src string, opts Options) (string, error) {
	src = strings.TrimSpace(strings.TrimPrefix(src, "file:"))
	if src == "" {
		return "", fmt.Errorf("files path: empty")
	}
	st, err := os.Stat(src)
	if err != nil {
		return "", fmt.Errorf("files path: %w", err)
	}
	base, err := loadFilesBaseline(workDir)
	if err != nil {
		return "", fmt.Errorf("files baseline: %w", err)
	}
	if len(base.Files) == 0 {
		// No prior full — take a full snapshot instead.
		path, err := dumpFilesFull(workDir, name, src, opts, st)
		if err != nil {
			return "", err
		}
		return path, nil
	}
	current, err := scanFilesTree(src)
	if err != nil {
		return "", err
	}
	changed := changedSince(current, base.Files)
	if len(changed) == 0 {
		// Empty incremental: write a tiny marker archive so the job succeeds.
		stage := filepath.Join(workDir, name+"-stage")
		_ = os.RemoveAll(stage)
		_ = os.MkdirAll(stage, 0o755)
		_ = os.WriteFile(filepath.Join(stage, ".vb-empty-incr"), []byte("no changes\n"), 0o644)
		out := outPath(workDir, name, ".tar.gz")
		if err := tarGzDir(stage, out); err != nil {
			return "", err
		}
		_ = os.RemoveAll(stage)
		return out, nil
	}
	stage := filepath.Join(workDir, name+"-stage")
	_ = os.RemoveAll(stage)
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return "", err
	}
	for _, rel := range changed {
		var from string
		if st.IsDir() {
			from = filepath.Join(src, filepath.FromSlash(rel))
		} else {
			from = src
		}
		to := filepath.Join(stage, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return "", err
		}
		if err := copyFilePath(from, to); err != nil {
			// Locked file: best-effort skip with note file
			_ = os.WriteFile(to+".error.txt", []byte(err.Error()), 0o644)
			continue
		}
	}
	out := outPath(workDir, name, ".tar.gz")
	if err := tarGzDir(stage, out); err != nil {
		return "", fmt.Errorf("files incr archive: %w", err)
	}
	_ = os.RemoveAll(stage)
	// Refresh baseline to current full tree so next incr is relative to this point.
	_ = saveFilesBaseline(workDir, src, current)
	return out, nil
}

// dumpFilesFull is the existing full-tree path, plus baseline capture.
func dumpFilesFull(workDir, name, src string, opts Options, st os.FileInfo) (string, error) {
	stage := filepath.Join(workDir, name+"-stage")
	_ = os.RemoveAll(stage)
	var staged string
	var err error
	if opts.UseVSS {
		staged, err = withVSSCopy(src, stage)
	} else {
		staged, err = directCopyTree(src, stage, st.IsDir())
	}
	if err != nil {
		return "", fmt.Errorf("files copy: %w", err)
	}
	out := outPath(workDir, name, ".tar.gz")
	if err := tarGzDir(staged, out); err != nil {
		if !st.IsDir() {
			tmp := outPath(workDir, name, ".bin")
			if e := copyFilePath(src, tmp); e == nil {
				p, e2 := gzipFile(tmp, outPath(workDir, name, ".bin.gz"))
				if e2 == nil {
					if tree, e3 := scanFilesTree(src); e3 == nil {
						_ = saveFilesBaseline(workDir, src, tree)
					}
				}
				return p, e2
			}
		}
		return "", fmt.Errorf("files archive: %v", err)
	}
	_ = os.RemoveAll(stage)
	if tree, e := scanFilesTree(src); e == nil {
		_ = saveFilesBaseline(workDir, src, tree)
	}
	return out, nil
}

// copyFileIO is used only if copyFilePath is unavailable in tests; real builds use platform.copyFilePath.
var _ = io.Copy
