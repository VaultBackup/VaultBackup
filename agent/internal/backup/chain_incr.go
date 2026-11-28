package backup

import (
	"fmt"
	"strings"
	"time"
)

// UpdateChainAfterIncr records a successful incremental backup on the current chain.
// Requires a prior full (LastFullKey set); otherwise returns an error so the caller
// can fall back or surface a clear message.
func UpdateChainAfterIncr(workDir, engine, objectKey string) (ChainState, error) {
	st, err := LoadChain(workDir)
	if err != nil {
		return st, err
	}
	if st.LastFullKey == "" && st.ChainID == "" {
		return st, fmt.Errorf("no full backup chain yet — run a full files backup before incremental")
	}
	if st.ChainID == "" {
		st.ChainID = fmt.Sprintf("%s-%d", strings.ReplaceAll(engine, "/", "-"), time.Now().Unix())
	}
	st.Engine = engine
	st.LastIncrAt = time.Now().UTC()
	st.LastIncrKey = objectKey
	st.Sequence++
	if err := SaveChain(workDir, st); err != nil {
		return st, err
	}
	return st, nil
}
