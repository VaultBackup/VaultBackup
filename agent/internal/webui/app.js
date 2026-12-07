(function () {
  function $(id) { return document.getElementById(id); }
  function api(url, opt) {
    return fetch(url, opt || {}).then(function (r) {
      return r.json().then(function (j) {
        if (!r.ok && j && j.error) throw new Error(j.error);
        return j;
      });
    });
  }

  var probeState = { db: false, dest: false };
  var termsVersion = "";
  var termsAlreadyAccepted = false;

  var TYPE_HINT = {
    full: "Complete dump. Base for later chains.",
    schema: "Structure only — no row data.",
    incremental: "Files only: changed paths since last full.",
    log: "Engine log shipping (WAL/binlog/trn/oplog). Needs archive dir + a prior full.",
    wal: "Postgres WAL segments. Needs archive dir + a prior full.",
    binlog: "MySQL binlog files from archive dir.",
    oplog: "Mongo oplog artifacts from archive dir.",
    rman: "Oracle RMAN via host tools."
  };
  var TYPES_BY_ENGINE = {
    postgres: ["full", "schema", "log"],
    cockroach: ["full", "schema"],
    mysql: ["full", "schema", "log"],
    mssql: ["full", "schema", "log"],
    mongodb: ["full", "log"], redis: ["full"], sqlite: ["full"],
    oracle: ["full", "schema", "rman"],
    files: ["full", "incremental"],
    quickbooks: ["full"], sage50: ["full"], access: ["full"],
    as400: ["full"], command: ["full"]
  };
  var URI_PH = {
    postgres: "postgres://user:pass@127.0.0.1:5432/db?sslmode=disable",
    cockroach: "postgres://user:pass@127.0.0.1:26257/db?sslmode=disable",
    mysql: "mysql://user:pass@127.0.0.1:3306/db",
    mssql: "sqlserver://user:pass@127.0.0.1:1433?database=db",
    mongodb: "mongodb://user:pass@127.0.0.1:27017/db",
    redis: "redis://127.0.0.1:6379/0",
    sqlite: "file:/path/to/database.db",
    oracle: "oracle://user:pass@host:1521/ORCL",
    files: "file:/path/to/folder",
    as400: "as400-ssh://user@host/MYLIB",
    command: "pg_dump …",
    quickbooks: "file:/path/to/company.qbw",
    sage50: "file:/path/to/company",
    access: "file:/path/to/db.accdb"
  };
  var URI_HINT = {
    postgres: "For WAL: ?archive_dir=/path or PG_WAL_ARCHIVE.",
    mysql: "For binlog: ?archive_dir=/path or MY_BINLOG_ARCHIVE.",
    mssql: "For log: ?archive_dir=/path or MSSQL_LOG_ARCHIVE.",
    mongodb: "For oplog: ?archive_dir=/path or MONGO_OPLOG_ARCHIVE.",
    oracle: "Add ?mode=rman for RMAN.",
    as400: "as400-ssh://… or file:/path.savf",
    files: "Folder path. Full builds the baseline.",
    default: "Use 127.0.0.1 if localhost resolves to IPv6."
  };

  function toast(msg, ok) {
    var t = $("toast");
    if (!t) return;
    t.textContent = msg;
    t.className = "toast " + (ok ? "ok" : "bad");
    setTimeout(function () { t.className = "toast hidden"; }, 2800);
  }

  function setStep(n) {
    document.querySelectorAll(".step").forEach(function (b) {
      var s = Number(b.getAttribute("data-step"));
      b.classList.toggle("on", s === n);
      b.classList.toggle("done", s < n);
    });
    document.querySelectorAll(".panel").forEach(function (p) {
      p.classList.toggle("on", p.getAttribute("data-panel") === String(n));
    });
    if (n === 4) {
      fillReview();
      refreshReviewProbeMsg();
    }
  }

  document.querySelectorAll(".step").forEach(function (b) {
    b.addEventListener("click", function () {
      setStep(Number(b.getAttribute("data-step")));
    });
  });

  function refreshBackupTypes() {
    var engine = ($("db_type") && $("db_type").value) || "postgres";
    var sel = $("backup_type");
    if (!sel) return;
    var allowed = TYPES_BY_ENGINE[engine] || ["full"];
    var prev = sel.value;
    var labels = { full: "Full", schema: "Schema only", incremental: "Incremental", log: "Log / continuous", wal: "Log / WAL", binlog: "Binlog", oplog: "Oplog", rman: "RMAN" };
    sel.innerHTML = "";
    allowed.forEach(function (t) {
      var o = document.createElement("option");
      o.value = t; o.textContent = labels[t] || t;
      sel.appendChild(o);
    });
    sel.value = allowed.indexOf(prev) >= 0 ? prev : allowed[0];
    refreshTypeHint();
    refreshUriHint();
  }
  function refreshTypeHint() {
    var bt = ($("backup_type") && $("backup_type").value) || "full";
    var el = $("type-hint");
    if (el) el.textContent = TYPE_HINT[bt] || "";
  }
  function refreshUriHint() {
    var engine = ($("db_type") && $("db_type").value) || "postgres";
    var ta = $("db_uri");
    if (ta && !ta.value.trim()) ta.placeholder = URI_PH[engine] || URI_PH.postgres;
    var h = $("uri-hint");
    if (h) h.textContent = URI_HINT[engine] || URI_HINT.default;
  }

  if ($("db_type")) {
    $("db_type").addEventListener("change", function () {
      probeState.db = false;
      if ($("db-probe-msg")) $("db-probe-msg").textContent = "Not tested yet.";
      refreshBackupTypes();
    });
  }
  if ($("backup_type")) $("backup_type").addEventListener("change", refreshTypeHint);

  $("next-1").addEventListener("click", function () {
    if (!termsAlreadyAccepted && !$("terms_accept").checked) {
      toast("Accept the license to continue", false);
      return;
    }
    setStep(2);
  });
  $("next-2").addEventListener("click", function () {
    if (!probeState.db) { toast("Test the database first", false); return; }
    setStep(3);
  });
  $("next-3").addEventListener("click", function () {
    if (!probeState.dest) { toast("Test the destination first", false); return; }
    setStep(4);
  });
  $("back-2").addEventListener("click", function () { setStep(1); });
  $("back-3").addEventListener("click", function () { setStep(2); });
  $("back-4").addEventListener("click", function () { setStep(3); });

  function toggleDest() {
    var mode = $("dest_mode").value;
    ["local", "s3", "azure", "webdav", "sftp"].forEach(function (k) {
      var el = document.getElementById("dest-" + k);
      if (el) el.classList.toggle("on", k === mode);
    });
  }
  $("dest_mode").addEventListener("change", function () {
    toggleDest();
    probeState.dest = false;
    refreshReviewProbeMsg();
  });
  toggleDest();
  refreshBackupTypes();

  function refreshReviewProbeMsg() {
    var el = $("review-probe-msg");
    if (!el) return;
    var parts = [];
    if (!probeState.db) parts.push("database");
    if (!probeState.dest) parts.push("destination");
    el.textContent = parts.length ? "Still need to test: " + parts.join(" and ") + "." : "Ready to save.";
  }

  function runDbTest(btn) {
    if (!$("db_uri").value.trim()) { toast("Connection required", false); return; }
    btn.disabled = true;
    api("/api/test-db", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ type: $("db_type").value, uri: $("db_uri").value.trim() })
    }).then(function (j) {
      probeState.db = !!j.ok;
      if ($("db-probe-msg")) $("db-probe-msg").textContent = j.ok ? (j.detail || "OK") : (j.detail || "Failed");
      toast(j.ok ? "OK" : (j.detail || "Failed"), !!j.ok);
      refreshReviewProbeMsg();
    }).catch(function (e) {
      probeState.db = false;
      if ($("db-probe-msg")) $("db-probe-msg").textContent = String(e.message || e);
      toast(String(e.message || e), false);
    }).then(function () { btn.disabled = false; });
  }
  function runDestTest(btn) {
    btn.disabled = true;
    api("/api/test-dest", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(bodyFromForm().destination)
    }).then(function (j) {
      probeState.dest = !!j.ok;
      if ($("dest-probe-msg")) $("dest-probe-msg").textContent = j.ok ? (j.detail || "OK") : (j.detail || "Failed");
      toast(j.ok ? "OK" : (j.detail || "Failed"), !!j.ok);
      refreshReviewProbeMsg();
    }).catch(function (e) {
      probeState.dest = false;
      if ($("dest-probe-msg")) $("dest-probe-msg").textContent = String(e.message || e);
      toast(String(e.message || e), false);
    }).then(function () { btn.disabled = false; });
  }
  $("btn-test-db").addEventListener("click", function () { runDbTest($("btn-test-db")); });
  $("btn-test-dest").addEventListener("click", function () { runDestTest($("btn-test-dest")); });
  if ($("btn-review-test-db")) $("btn-review-test-db").addEventListener("click", function () { runDbTest($("btn-review-test-db")); });
  if ($("btn-review-test-dest")) $("btn-review-test-dest").addEventListener("click", function () { runDestTest($("btn-review-test-dest")); });

  function bodyFromForm() {
    return {
      terms_accepted: termsAlreadyAccepted || !!$("terms_accept").checked,
      terms_version: termsVersion,
      name: $("name").value.trim(),
      schedule: $("schedule").value.trim() || "0 3 * * *",
      retention: Number($("retention").value) || 14,
      license: { token: $("token").value.trim() },
      database: {
        type: $("db_type").value,
        uri: $("db_uri").value.trim(),
        backup_type: $("backup_type").value
      },
      destination: {
        mode: $("dest_mode").value,
        local_dir: $("local_dir") ? $("local_dir").value.trim() : "",
        s3_endpoint: $("s3_endpoint") ? $("s3_endpoint").value.trim() : "",
        s3_region: $("s3_region") ? $("s3_region").value.trim() : "",
        s3_bucket: $("s3_bucket") ? $("s3_bucket").value.trim() : "",
        s3_prefix: $("s3_prefix") ? $("s3_prefix").value.trim() : "",
        s3_access_key: $("s3_access_key") ? $("s3_access_key").value.trim() : "",
        s3_secret_key: $("s3_secret_key") ? $("s3_secret_key").value.trim() : "",
        azure_account: $("azure_account") ? $("azure_account").value.trim() : "",
        azure_container: $("azure_container") ? $("azure_container").value.trim() : "",
        azure_key: $("azure_key") ? $("azure_key").value.trim() : "",
        azure_prefix: $("azure_prefix") ? $("azure_prefix").value.trim() : "",
        webdav_url: $("webdav_url") ? $("webdav_url").value.trim() : "",
        webdav_user: $("webdav_user") ? $("webdav_user").value.trim() : "",
        webdav_password: $("webdav_password") ? $("webdav_password").value.trim() : "",
        sftp_host: $("sftp_host") ? $("sftp_host").value.trim() : "",
        sftp_user: $("sftp_user") ? $("sftp_user").value.trim() : "",
        sftp_password: $("sftp_password") ? $("sftp_password").value.trim() : "",
        sftp_key_file: $("sftp_key_file") ? $("sftp_key_file").value.trim() : "",
        sftp_path: $("sftp_path") ? $("sftp_path").value.trim() : "",
        sftp_insecure: !!($("sftp_insecure") && $("sftp_insecure").checked)
      },
      security: { encrypt: !!$("encrypt").checked }
    };
  }

  function fillReview() {
    var b = bodyFromForm();
    $("review").textContent =
      "Name: " + (b.name || "(unnamed)") + "\n" +
      "Schedule: " + b.schedule + "\n" +
      "DB: " + b.database.type + " / " + b.database.backup_type + (b.database.uri ? " / URI set" : " / URI missing") + "\n" +
      "Dest: " + b.destination.mode + "\n" +
      "Encrypt: " + b.security.encrypt + "\n" +
      "License: " + (b.terms_accepted ? "accepted" : "pending");
  }

  $("btn-save").addEventListener("click", function () {
    if (!termsAlreadyAccepted && !$("terms_accept").checked) {
      toast("Accept the license on step 1", false); setStep(1); return;
    }
    if (!probeState.db) { toast("Test the database first", false); setStep(2); return; }
    if (!probeState.dest) { toast("Test the destination first", false); setStep(3); return; }
    api("/api/config", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(bodyFromForm())
    }).then(function (j) {
      toast(j.ok ? "Saved" : "Save failed", !!j.ok);
      $("token").value = "";
      return refreshStatus();
    }).catch(function (e) { toast(String(e.message || e), false); });
  });

  $("btn-license").addEventListener("click", function () {
    api("/api/test-license", { method: "POST" }).then(function (j) {
      toast(j.allowed || j.ok ? "License OK" : (j.reason || "License check failed"), !!(j.allowed || j.ok));
      return refreshStatus();
    }).catch(function (e) { toast(String(e.message || e), false); });
  });

  $("btn-run").addEventListener("click", function () {
    api("/api/run-once", { method: "POST" }).then(function () {
      toast("Started", true);
      setTimeout(refreshHistory, 1500);
    }).catch(function (e) { toast(String(e.message || e), false); });
  });

  function refreshStatus() {
    return api("/api/status").then(function (j) {
      if ($("status")) $("status").textContent = JSON.stringify(j, null, 2);
      var pill = $("status-pill");
      if (j.licenseOk) {
        pill.textContent = "License OK";
        pill.className = "badge ok";
      } else {
        pill.textContent = j.licenseReason || "License";
        pill.className = "badge";
      }
      if ($("kpi-lic")) $("kpi-lic").textContent = j.licenseOk ? "OK" : (j.licenseReason || "—");
      if ($("kpi-db")) $("kpi-db").textContent = (j.database && j.database.ok) ? "Reachable" : "—";
      if ($("kpi-sch")) $("kpi-sch").textContent = j.name ? (j.complete ? "Configured" : "Incomplete") : "—";
      if (j.termsAccepted) {
        termsAlreadyAccepted = true;
        var note = $("terms-note");
        if (note) {
          note.textContent = "Accepted (v" + (j.termsVersion || termsVersion || "?") + ").";
          note.classList.remove("hidden");
        }
        var wrap = $("terms-accept-wrap");
        if (wrap) wrap.classList.add("hidden");
        if ($("terms_accept")) $("terms_accept").checked = true;
      }
    }).catch(function () {});
  }

  function loadTerms() {
    return api("/api/terms").then(function (j) {
      termsVersion = j.version || j.terms_version || "";
      var box = $("terms-text");
      if (box) box.textContent = j.text || j.terms || "See console for terms.";
      if (j.accepted || j.terms_accepted) {
        termsAlreadyAccepted = true;
        var note = $("terms-note");
        if (note) {
          note.textContent = "Accepted (v" + (termsVersion || "?") + ").";
          note.classList.remove("hidden");
        }
        var wrap = $("terms-accept-wrap");
        if (wrap) wrap.classList.add("hidden");
        if ($("terms_accept")) $("terms_accept").checked = true;
      }
    }).catch(function () {
      var box = $("terms-text");
      if (box) box.textContent = "Could not load terms.";
    });
  }

  function refreshHistory() {
    return api("/api/history").then(function (j) {
      var el = $("history");
      if (!el) return;
      var items = j.history || j.items || [];
      if (!items.length) { el.textContent = "No runs yet."; return; }
      el.textContent = items.slice(0, 8).map(function (h) {
        return (h.at || h.time || "") + "  " + (h.status || h.code || "") + "  " + (h.detail || h.message || "");
      }).join("\n");
    }).catch(function () {});
  }

  function refreshStorage() {
    return api("/api/backups").then(function (j) {
      var list = $("storage-list");
      var mode = $("storage-mode");
      if (mode) mode.textContent = j.mode ? ("Mode: " + j.mode) : "";
      var objs = j.objects || j.backups || [];
      if (!list) return;
      if (!objs.length) {
        list.className = "hist-empty";
        list.textContent = "Empty.";
        return;
      }
      list.className = "";
      list.innerHTML = "";
      objs.forEach(function (o) {
        var row = document.createElement("div");
        row.className = "backup-row";
        var key = o.key || o.Key || "";
        var size = o.size != null ? o.size : o.Size;
        var meta = document.createElement("div");
        meta.innerHTML = "<div>" + key + "</div><div class=\"meta\">" + (size != null ? (Math.round(size / 1024) + " KB") : "") + (o.modTime ? " · " + o.modTime : "") + "</div>";
        var acts = document.createElement("div");
        acts.className = "backup-actions";
        var btnR = document.createElement("button");
        btnR.type = "button"; btnR.className = "btn btn-ghost"; btnR.textContent = "Restore";
        btnR.onclick = function () {
          api("/api/backups/get", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ key: key }) })
            .then(function (j) {
              var msg = "Restored to work dir";
              if (j && j.notes_file) msg += " (see RESTORE-NOTES.txt)";
              else if (j && j.notes) msg += " — " + String(j.notes).slice(0, 80);
              toast(msg, true);
            })
            .catch(function (e) { toast(String(e.message || e), false); });
        };
        var btnD = document.createElement("button");
        btnD.type = "button"; btnD.className = "btn btn-ghost"; btnD.textContent = "Delete";
        btnD.onclick = function () {
          if (!confirm("Delete " + key + "?")) return;
          api("/api/backups/delete", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ key: key }) })
            .then(function () { toast("Deleted", true); return refreshStorage(); })
            .catch(function (e) { toast(String(e.message || e), false); });
        };
        acts.appendChild(btnR); acts.appendChild(btnD);
        row.appendChild(meta); row.appendChild(acts);
        list.appendChild(row);
      });
    }).catch(function (e) {
      var list = $("storage-list");
      if (list) { list.className = "hist-empty"; list.textContent = "List failed: " + (e.message || e); }
    });
  }

  var btnStor = $("btn-refresh-storage");
  if (btnStor) btnStor.addEventListener("click", function () { refreshStorage(); });

  api("/api/config").then(function (c) {
    if (!c) return;
    if (c.name) $("name").value = c.name;
    if (c.schedule) $("schedule").value = c.schedule;
    if (c.retention) $("retention").value = c.retention;
    if (c.database) {
      if (c.database.type) $("db_type").value = c.database.type;
      if (c.database.uri) $("db_uri").value = c.database.uri;
      refreshBackupTypes();
      if (c.database.backup_type) {
        try { $("backup_type").value = c.database.backup_type; } catch (e) {}
        refreshTypeHint();
      }
    }
    if (c.destination) {
      if (c.destination.mode) $("dest_mode").value = c.destination.mode;
      ["local_dir","s3_endpoint","s3_region","s3_bucket","s3_prefix","s3_access_key","azure_account","azure_container","azure_prefix","webdav_url","webdav_user","sftp_host","sftp_user","sftp_path","sftp_key_file"].forEach(function (k) {
        if (c.destination[k] != null && $(k)) $(k).value = c.destination[k];
      });
      if ($("sftp_insecure") && typeof c.destination.sftp_insecure === "boolean") {
        $("sftp_insecure").checked = !!c.destination.sftp_insecure;
      }
      toggleDest();
    }
    if (c.security && typeof c.security.encrypt === "boolean") $("encrypt").checked = !!c.security.encrypt;
    if (c.terms_accepted && c.terms_version && c.terms_version === termsVersion) {
      termsAlreadyAccepted = true;
    }
  }).catch(function () {});

  loadTerms();
  refreshStatus();
  refreshHistory();
  refreshStorage();
})();
