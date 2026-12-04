(function () {
  function $(id) { return document.getElementById(id); }
  function api(url, opt) {
    return fetch(url, opt || {}).then(function (r) {
      return r.json().then(function (j) {
        if (!r.ok && j && j.error) throw new Error(j.error);
        return j;
      }).catch(function () {
        if (!r.ok) throw new Error("HTTP " + r.status);
        return {};
      });
    });
  }

  var probeState = { db: false, dest: false };
  var termsVersion = "";
  var termsAlreadyAccepted = false;

  var TYPE_HELP = {
    full: { tag: "full", cls: "tag-full", text: "Complete logical dump of the database (or full tree for files). Base for any later log/WAL or files-incremental chain." },
    schema: { tag: "schema", cls: "tag-schema", text: "DDL only — tables, indexes, routines. No row data. Useful for structure-only clones." },
    incremental: { tag: "incr", cls: "tag-incr", text: "Files engine only: packs paths whose mtime/size changed since the last full (baseline in work_dir). Not SQL table-level and not WAL/binlog PITR." },
    log: { tag: "log", cls: "tag-log", text: "PostgreSQL WAL archive shipping (PITR foundation). Packs new 24-hex segments from PG_WAL_ARCHIVE or ?archive_dir=. Requires a prior full base; recovery is operator-driven." },
    wal: { tag: "log", cls: "tag-log", text: "Alias for log — ships new PostgreSQL WAL segments for continuous recovery. Not a standalone dump." },
    rman: { tag: "rman", cls: "tag-rman", text: "Oracle RMAN via host tools (rman on PATH). Prefer ORACLE_BACKUP=rman or URI ?mode=rman. Physical/backup-set style when configured." }
  };

  var TYPES_BY_ENGINE = {
    postgres: ["full", "schema", "log"],
    cockroach: ["full", "schema"],
    mysql: ["full", "schema"],
    mssql: ["full", "schema"],
    mongodb: ["full"],
    redis: ["full"],
    sqlite: ["full"],
    oracle: ["full", "schema", "rman"],
    files: ["full", "incremental"],
    quickbooks: ["full"],
    sage50: ["full"],
    access: ["full"],
    as400: ["full"],
    command: ["full"]
  };

  var URI_PLACEHOLDERS = {
    postgres: "postgres://user:pass@127.0.0.1:5432/db?sslmode=disable",
    cockroach: "postgres://user:pass@127.0.0.1:26257/db?sslmode=disable",
    mysql: "mysql://user:pass@127.0.0.1:3306/db",
    mssql: "sqlserver://user:pass@127.0.0.1:1433?database=db",
    mongodb: "mongodb://user:pass@127.0.0.1:27017/db",
    redis: "redis://127.0.0.1:6379/0",
    sqlite: "file:/path/to/database.db",
    oracle: "oracle://user:pass@host:1521/ORCL",
    files: "file:/path/to/folder",
    as400: "as400-ssh://user:pass@ibmi.example.com/MYLIB",
    command: "pg_dump --format=custom …",
    quickbooks: "file:/path/to/company.qbw",
    sage50: "file:/path/to/company",
    access: "file:/path/to/db.accdb"
  };

  var URI_HINTS = {
    postgres: "Prefer 127.0.0.1. For WAL shipping add ?archive_dir=/path or set PG_WAL_ARCHIVE.",
    oracle: "oracle://user:pass@host:1521/ORCL — use ?mode=rman or ORACLE_BACKUP=rman for RMAN.",
    as400: "as400-ssh://user@host/LIB1,LIB2 or file:/path/to/lib.savf",
    files: "Folder path or file:/path — full builds baseline; incremental packs changed files only.",
    default: "Prefer 127.0.0.1 over localhost for SQL engines. Built-in dumps work without client tools."
  };

  function toast(msg, ok) {
    var t = $("toast");
    if (!t) return;
    t.textContent = msg;
    t.className = "toast show " + (ok ? "ok" : "err");
    setTimeout(function () { t.className = "toast"; }, 3200);
  }

  function setStep(n) {
    document.querySelectorAll(".wizard-step").forEach(function (el) {
      el.classList.toggle("active", Number(el.getAttribute("data-step")) === n);
    });
    document.querySelectorAll("#wizard-steps span").forEach(function (sp) {
      sp.classList.toggle("on", Number(sp.getAttribute("data-step")) === n);
    });
    if (n === 4) fillReview();
  }

  function allowedTypes(engine) {
    return TYPES_BY_ENGINE[engine] || ["full"];
  }

  function refreshBackupTypes() {
    var engine = ($("db_type") && $("db_type").value) || "postgres";
    var sel = $("backup_type");
    if (!sel) return;
    var allowed = allowedTypes(engine);
    var prev = sel.value;
    sel.innerHTML = "";
    var labels = {
      full: "Full",
      schema: "Schema only",
      incremental: "Incremental (files only)",
      log: "Log / WAL (Postgres PITR)",
      wal: "Log / WAL (Postgres PITR)",
      rman: "RMAN (Oracle host tools)"
    };
    allowed.forEach(function (t) {
      var opt = document.createElement("option");
      opt.value = t;
      opt.textContent = labels[t] || t;
      sel.appendChild(opt);
    });
    if (allowed.indexOf(prev) >= 0) sel.value = prev;
    else sel.value = allowed[0];
    refreshTypeHelp();
    refreshUriHints();
  }

  function refreshTypeHelp() {
    var bt = ($("backup_type") && $("backup_type").value) || "full";
    var help = TYPE_HELP[bt] || TYPE_HELP.full;
    var el = $("type-help");
    if (el) {
      el.innerHTML = '<span class="tag ' + help.cls + '">' + help.tag + "</span>" + help.text;
    }
    var callout = $("wal-callout");
    if (callout) {
      var show = (bt === "log" || bt === "wal");
      callout.classList.toggle("show", show);
    }
  }

  function refreshUriHints() {
    var engine = ($("db_type") && $("db_type").value) || "postgres";
    var ta = $("db_uri");
    if (ta && !ta.value.trim()) {
      ta.placeholder = URI_PLACEHOLDERS[engine] || URI_PLACEHOLDERS.postgres;
    }
    var hint = $("uri-hint");
    if (hint) hint.textContent = URI_HINTS[engine] || URI_HINTS.default;
  }

  if ($("db_type")) {
    $("db_type").addEventListener("change", function () {
      probeState.db = false;
      if ($("db-probe-msg")) $("db-probe-msg").textContent = "Test the connection so we know this machine can reach the database.";
      refreshBackupTypes();
    });
  }
  if ($("backup_type")) {
    $("backup_type").addEventListener("change", refreshTypeHelp);
  }

  var DEST_FIELDS = {
    local: [
      { id: "local_dir", label: "Local directory", placeholder: "/var/backups/vaultbackup" }
    ],
    s3: [
      { id: "s3_endpoint", label: "Endpoint (optional for AWS)", placeholder: "https://s3.amazonaws.com" },
      { id: "s3_region", label: "Region", placeholder: "us-east-1" },
      { id: "s3_bucket", label: "Bucket", placeholder: "my-backups" },
      { id: "s3_prefix", label: "Prefix", placeholder: "agent/" },
      { id: "s3_access_key", label: "Access key", placeholder: "" },
      { id: "s3_secret_key", label: "Secret key", placeholder: "", type: "password" }
    ],
    azure: [
      { id: "azure_account", label: "Storage account", placeholder: "" },
      { id: "azure_container", label: "Container", placeholder: "backups" },
      { id: "azure_key", label: "Account key", placeholder: "", type: "password" },
      { id: "azure_prefix", label: "Prefix", placeholder: "agent/" }
    ],
    webdav: [
      { id: "webdav_url", label: "WebDAV URL", placeholder: "https://nextcloud.example/remote.php/dav/files/user/Backups" },
      { id: "webdav_user", label: "Username", placeholder: "" },
      { id: "webdav_password", label: "Password / app password", placeholder: "", type: "password" }
    ],
    sftp: [
      { id: "sftp_host", label: "Host", placeholder: "sftp.example.com" },
      { id: "sftp_user", label: "User", placeholder: "" },
      { id: "sftp_password", label: "Password (or leave blank for key)", placeholder: "", type: "password" },
      { id: "sftp_key_file", label: "Private key path", placeholder: "/home/user/.ssh/id_rsa" },
      { id: "sftp_path", label: "Remote path", placeholder: "/backups" }
    ]
  };

  function renderDestFields() {
    var mode = ($("dest_mode") && $("dest_mode").value) || "local";
    var host = $("dest-fields");
    if (!host) return;
    host.innerHTML = "";
    (DEST_FIELDS[mode] || []).forEach(function (f) {
      var div = document.createElement("div");
      div.className = "field";
      div.innerHTML =
        '<label for="' + f.id + '">' + f.label + "</label>" +
        '<input id="' + f.id + '" type="' + (f.type || "text") + '" placeholder="' + (f.placeholder || "") + '" autocomplete="off"/>';
      host.appendChild(div);
    });
    var wrap = $("sftp_insecure_wrap");
    if (wrap) wrap.style.display = mode === "sftp" ? "" : "none";
  }

  if ($("dest_mode")) {
    $("dest_mode").addEventListener("change", function () {
      probeState.dest = false;
      if ($("dest-probe-msg")) $("dest-probe-msg").textContent = "Probe writes a tiny object to verify credentials.";
      renderDestFields();
    });
  }

  if ($("next-1")) $("next-1").addEventListener("click", function () {
    if (!termsAlreadyAccepted && $("terms_accepted") && !$("terms_accepted").checked) {
      toast("Please accept the EULA to continue", false);
      return;
    }
    setStep(2);
  });
  if ($("next-2")) $("next-2").addEventListener("click", function () {
    if (!probeState.db) {
      toast("Test the database connection first", false);
      return;
    }
    setStep(3);
  });
  if ($("next-3")) $("next-3").addEventListener("click", function () {
    if (!probeState.dest) {
      toast("Test the destination connection first", false);
      return;
    }
    setStep(4);
  });
  if ($("back-2")) $("back-2").addEventListener("click", function () { setStep(1); });
  if ($("back-3")) $("back-3").addEventListener("click", function () { setStep(2); });
  if ($("back-4")) $("back-4").addEventListener("click", function () { setStep(3); });

  function bodyFromForm() {
    var dest = { mode: ($("dest_mode") && $("dest_mode").value) || "local" };
    var mode = dest.mode;
    (DEST_FIELDS[mode] || []).forEach(function (f) {
      var el = $(f.id);
      if (el) dest[f.id] = el.value.trim();
    });
    if ($("sftp_insecure")) dest.sftp_insecure = !!$("sftp_insecure").checked;

    return {
      terms_accepted: termsAlreadyAccepted || !!($("terms_accepted") && $("terms_accepted").checked),
      terms_version: termsVersion,
      name: ($("agent_name") && $("agent_name").value.trim()) || "",
      license: { token: ($("license_token") && $("license_token").value.trim()) || "" },
      database: {
        type: ($("db_type") && $("db_type").value) || "postgres",
        uri: ($("db_uri") && $("db_uri").value.trim()) || "",
        backup_type: ($("backup_type") && $("backup_type").value) || "full",
        use_vss: !!($("use_vss") && $("use_vss").checked),
        prefer_native_tools: !!($("prefer_native") && $("prefer_native").checked)
      },
      destination: dest
    };
  }

  function fillReview() {
    var b = bodyFromForm();
    var el = $("review-summary");
    if (!el) return;
    var lines = [
      "Name: " + (b.name || "(unnamed)"),
      "Engine: " + b.database.type + " · type=" + b.database.backup_type,
      "URI: " + (b.database.uri ? "set" : "missing"),
      "Destination: " + b.destination.mode,
      "EULA: " + (b.terms_accepted ? "accepted" : "not accepted")
    ];
    if (b.database.backup_type === "log" || b.database.backup_type === "wal") {
      lines.push("Note: log/WAL shipping needs PG_WAL_ARCHIVE or ?archive_dir= and a prior full base.");
    }
    if (b.database.backup_type === "incremental") {
      lines.push("Note: files incremental needs a prior full to establish baseline.");
    }
    el.textContent = lines.join(" · ");
  }

  function runDbTest(btn) {
    var uri = $("db_uri") && $("db_uri").value.trim();
    if (!uri) { toast("Connection URI is required", false); return; }
    if (btn) btn.disabled = true;
    api("/api/test-db", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ type: $("db_type").value, uri: uri })
    }).then(function (j) {
      if (j.ok) {
        probeState.db = true;
        if ($("db-probe-msg")) $("db-probe-msg").textContent = j.detail || "Database is reachable.";
        toast("Database is reachable", true);
      } else {
        probeState.db = false;
        if ($("db-probe-msg")) $("db-probe-msg").textContent = j.detail || "Database test failed";
        toast(j.detail || "Database test failed", false);
      }
    }).catch(function (e) {
      probeState.db = false;
      if ($("db-probe-msg")) $("db-probe-msg").textContent = String(e.message || e);
      toast(String(e.message || e), false);
    }).then(function () { if (btn) btn.disabled = false; });
  }

  function runDestTest(btn) {
    if (btn) btn.disabled = true;
    api("/api/test-dest", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(bodyFromForm().destination)
    }).then(function (j) {
      if (j.ok) {
        probeState.dest = true;
        if ($("dest-probe-msg")) $("dest-probe-msg").textContent = j.detail || "Destination is ready.";
        toast("Destination is ready", true);
      } else {
        probeState.dest = false;
        if ($("dest-probe-msg")) $("dest-probe-msg").textContent = j.detail || "Destination test failed";
        toast(j.detail || "Destination test failed", false);
      }
    }).catch(function (e) {
      probeState.dest = false;
      if ($("dest-probe-msg")) $("dest-probe-msg").textContent = String(e.message || e);
      toast(String(e.message || e), false);
    }).then(function () { if (btn) btn.disabled = false; });
  }

  if ($("btn-test-db")) $("btn-test-db").addEventListener("click", function () { runDbTest($("btn-test-db")); });
  if ($("btn-test-dest")) $("btn-test-dest").addEventListener("click", function () { runDestTest($("btn-test-dest")); });

  if ($("btn-save")) $("btn-save").addEventListener("click", function () {
    if (!termsAlreadyAccepted && $("terms_accepted") && !$("terms_accepted").checked) {
      toast("Accept the EULA on step 1 before saving", false);
      setStep(1);
      return;
    }
    if (!probeState.db) { toast("Test the database connection first", false); setStep(2); return; }
    if (!probeState.dest) { toast("Test the destination connection first", false); setStep(3); return; }
    api("/api/config", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(bodyFromForm())
    }).then(function (j) {
      toast(j.ok !== false ? "Configuration saved" : (j.error || "Save failed"), j.ok !== false);
      if ($("license_token")) $("license_token").value = "";
      return refreshStatus();
    }).catch(function (e) { toast(String(e.message || e), false); });
  });

  if ($("btn-run")) $("btn-run").addEventListener("click", function () {
    api("/api/run-once", { method: "POST" }).then(function () {
      toast("Backup started", true);
      setTimeout(refreshHistory, 1500);
    }).catch(function (e) { toast(String(e.message || e), false); });
  });

  function refreshStatus() {
    return api("/api/status").then(function (j) {
      var pill = $("status-pill");
      var body = $("status-body");
      if (j.licenseOk || j.allowed) {
        if (pill) { pill.textContent = "License OK"; pill.className = "status-pill ok"; }
      } else {
        var reason = j.licenseReason || j.reason || "License";
        if (pill) {
          pill.textContent = reason;
          pill.className = "status-pill " + (reason.toLowerCase().indexOf("bound") >= 0 ? "warn" : "err");
        }
      }
      if (body) {
        var parts = [];
        if (j.name) parts.push("Agent: " + j.name);
        if (j.version) parts.push("v" + j.version);
        if (j.database && j.database.type) parts.push("DB: " + j.database.type);
        if (j.destination && j.destination.mode) parts.push("Dest: " + j.destination.mode);
        body.textContent = parts.length ? parts.join(" · ") : JSON.stringify(j);
      }
      if (j.termsAccepted || j.terms_accepted) {
        termsAlreadyAccepted = true;
        if ($("terms_accepted")) $("terms_accepted").checked = true;
      }
    }).catch(function () {});
  }

  function loadTerms() {
    return api("/api/terms").then(function (j) {
      termsVersion = j.version || j.terms_version || "";
      var box = $("eula-text");
      if (box) box.textContent = j.text || j.terms || "See console for license terms.";
      if (j.accepted || j.terms_accepted) {
        termsAlreadyAccepted = true;
        if ($("terms_accepted")) $("terms_accepted").checked = true;
      }
    }).catch(function () {
      var box = $("eula-text");
      if (box) box.textContent = "Could not load terms. You can still proceed after accepting below.";
    });
  }

  function fmtSize(n) {
    if (n == null || isNaN(n)) return "—";
    if (n < 1024) return n + " B";
    if (n < 1048576) return (n / 1024).toFixed(1) + " KB";
    return (n / 1048576).toFixed(1) + " MB";
  }

  function kindBadge(kind) {
    if (!kind) return "";
    var k = String(kind).toLowerCase();
    return '<span class="badge-kind ' + k + '">' + k + "</span>";
  }

  function refreshHistory() {
    return api("/api/history").then(function (j) {
      var tb = $("history-body");
      if (!tb) return;
      var items = j.history || j.items || [];
      if (!items.length) {
        tb.innerHTML = '<tr><td colspan="5" class="hint">No runs yet</td></tr>';
        return;
      }
      tb.innerHTML = items.slice(0, 12).map(function (h) {
        var when = h.finished || h.Finished || h.started || h.Started || h.at || "";
        if (when && when.length > 19) when = when.slice(0, 19).replace("T", " ");
        var typ = h.type || h.Type || "—";
        var st = h.status || h.Status || h.code || "";
        var size = fmtSize(h.size_bytes != null ? h.size_bytes : h.SizeBytes);
        var msg = h.message || h.Message || h.error || h.Error || "";
        return "<tr><td>" + when + "</td><td>" + typ + "</td><td>" + st + "</td><td>" + size + "</td><td>" + msg + "</td></tr>";
      }).join("");
    }).catch(function () {});
  }

  function refreshBackups() {
    return api("/api/backups").then(function (j) {
      var tb = $("backups-body");
      if (!tb) return;
      var objs = j.objects || j.backups || [];
      if (!objs.length) {
        tb.innerHTML = '<tr><td colspan="5" class="hint">No objects listed yet</td></tr>';
        return;
      }
      tb.innerHTML = "";
      objs.forEach(function (o) {
        var key = o.key || o.Key || "";
        var size = o.size != null ? o.size : o.Size;
        var mod = o.modTime || o.ModTime || o.mtime || "";
        if (mod && mod.length > 19) mod = mod.slice(0, 19).replace("T", " ");
        var kind = o.kind || o.Kind || (o.chain && o.chain.kind) || "";
        var tr = document.createElement("tr");
        tr.innerHTML =
          "<td style=\"word-break:break-all\">" + key + "</td>" +
          "<td>" + kindBadge(kind) + "</td>" +
          "<td>" + fmtSize(size) + "</td>" +
          "<td>" + mod + "</td>" +
          '<td class="actions"></td>';
        var acts = tr.querySelector(".actions");
        var btnR = document.createElement("button");
        btnR.type = "button";
        btnR.className = "btn btn-ghost";
        btnR.textContent = "Restore";
        btnR.onclick = function () {
          api("/api/backups/get", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ key: key })
          }).then(function (res) {
            var note = (res && res.notes) ? (" — " + res.notes) : "";
            toast("Restore finished" + note, true);
          }).catch(function (e) { toast(String(e.message || e), false); });
        };
        var btnD = document.createElement("button");
        btnD.type = "button";
        btnD.className = "btn btn-ghost";
        btnD.textContent = "Delete";
        btnD.onclick = function () {
          if (!confirm("Delete " + key + "?")) return;
          api("/api/backups/delete", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ key: key })
          }).then(function () { toast("Deleted", true); return refreshBackups(); })
            .catch(function (e) { toast(String(e.message || e), false); });
        };
        acts.appendChild(btnR);
        acts.appendChild(btnD);
        tb.appendChild(tr);
      });
    }).catch(function (e) {
      var tb = $("backups-body");
      if (tb) tb.innerHTML = '<tr><td colspan="5" class="hint">Could not list: ' + (e.message || e) + "</td></tr>";
    });
  }

  if ($("btn-refresh-backups")) {
    $("btn-refresh-backups").addEventListener("click", function () { refreshBackups(); });
  }

  api("/api/config").then(function (c) {
    if (!c) return;
    if (c.name && $("agent_name")) $("agent_name").value = c.name;
    if (c.database) {
      if (c.database.type && $("db_type")) $("db_type").value = c.database.type;
      if (c.database.uri && $("db_uri")) $("db_uri").value = c.database.uri;
      refreshBackupTypes();
      if (c.database.backup_type && $("backup_type")) {
        try { $("backup_type").value = c.database.backup_type; } catch (e) {}
      }
      if ($("use_vss") && typeof c.database.use_vss === "boolean") $("use_vss").checked = !!c.database.use_vss;
      if ($("prefer_native") && typeof c.database.prefer_native_tools === "boolean") {
        $("prefer_native").checked = !!c.database.prefer_native_tools;
      }
      refreshTypeHelp();
    }
    if (c.destination) {
      if (c.destination.mode && $("dest_mode")) $("dest_mode").value = c.destination.mode;
      renderDestFields();
      Object.keys(c.destination).forEach(function (k) {
        if ($(k) && c.destination[k] != null && k !== "mode" && k !== "sftp_insecure") {
          $(k).value = c.destination[k];
        }
      });
      if ($("sftp_insecure") && typeof c.destination.sftp_insecure === "boolean") {
        $("sftp_insecure").checked = !!c.destination.sftp_insecure;
      }
    } else {
      renderDestFields();
    }
    if (c.terms_accepted && c.terms_version) {
      termsAlreadyAccepted = true;
      if ($("terms_accepted")) $("terms_accepted").checked = true;
    }
  }).catch(function () { renderDestFields(); refreshBackupTypes(); });

  refreshBackupTypes();
  renderDestFields();
  loadTerms();
  refreshStatus();
  refreshHistory();
  refreshBackups();
  setInterval(function () {
    refreshStatus();
    refreshHistory();
  }, 10000);
})();
