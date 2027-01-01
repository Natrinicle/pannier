(() => {
  const gate = document.getElementById("gate");
  const app = document.getElementById("app");
  const pwInput = document.getElementById("pw");
  let token = sessionStorage.getItem("pannier-token") || "";
  let openBagId = "";
  let openBag = null;

  function headers() {
    return { Authorization: "Bearer " + token, "Content-Type": "application/json" };
  }

  async function api(path, opts) {
    const res = await fetch(path, Object.assign({ headers: headers() }, opts || {}));
    if (res.status === 401) {
      showGate();
      throw new Error("unauthorized");
    }
    if (!res.ok) {
      const t = await res.text();
      throw new Error(t || res.statusText);
    }
    if (res.headers.get("content-type") && res.headers.get("content-type").includes("json")) {
      return res.json();
    }
    return res.text();
  }

  function showGate() {
    app.classList.add("hidden");
    gate.classList.remove("hidden");
  }
  function showApp() {
    gate.classList.add("hidden");
    app.classList.remove("hidden");
  }

  function showView(name) {
    document.querySelectorAll(".rail nav button").forEach((b) => {
      b.classList.toggle("on", b.dataset.view === name);
    });
    document.querySelectorAll(".view").forEach((v) => v.classList.add("hidden"));
    document.getElementById("view-" + name).classList.remove("hidden");
  }

  document.getElementById("unlock").addEventListener("click", tryUnlock);
  pwInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter") tryUnlock();
  });

  async function tryUnlock() {
    token = pwInput.value || token;
    sessionStorage.setItem("pannier-token", token);
    try {
      await boot();
    } catch (err) {
      pwInput.select();
    }
  }

  document.querySelectorAll(".rail nav button").forEach((btn) => {
    btn.addEventListener("click", () => showView(btn.dataset.view));
  });

  let debounceTimer;
  function livePatch(body) {
    clearTimeout(debounceTimer);
    debounceTimer = setTimeout(async () => {
      try {
        await api("/v1/config", { method: "PATCH", body: JSON.stringify(body) });
        const errEl = document.getElementById("dest-err");
        if (errEl) errEl.textContent = "";
      } catch (err) {
        console.warn(err);
        const errEl = document.getElementById("dest-err");
        if (errEl) errEl.textContent = String(err.message || err);
      }
    }, 400);
  }

  function lines(el) {
    if (!el) return [];
    return el.value.split(/\n+/).map((s) => s.trim()).filter(Boolean);
  }

  function currentSelection(cfg) {
    const selection = Object.assign({}, cfg.selection);
    document.querySelectorAll("[data-sel]").forEach((el) => {
      selection[el.dataset.sel] = el.checked;
    });
    selection.containers = lines(document.getElementById("include-containers"));
    selection.skipContainers = lines(document.getElementById("skip-containers"));
    selection.namespaces = lines(document.getElementById("namespaces"));
    selection.composeProjects = lines(document.getElementById("compose-projects"));
    selection.lxcNames = lines(document.getElementById("lxc-names"));
    selection.skipLxc = lines(document.getElementById("skip-lxc"));
    selection.hostPaths = lines(document.getElementById("host-paths"));
    return selection;
  }

  function field(root, key) {
    const el = root.querySelector("[data-loc='" + key + "']");
    return el ? el.value : "";
  }

  function readLocations(root) {
    if (!root) return [];
    const card = root.querySelector(":scope > .location-card");
    if (!card) return [];
    const liveOn = !!(card.querySelector("[data-loc-mode='live']") && card.querySelector("[data-loc-mode='live']").checked);
    const rem = {
      name: field(card, "name") || "off-side",
      endpoint: field(card, "endpoint"),
      bucket: field(card, "bucket"),
      prefix: field(card, "prefix"),
      objectLock: !liveOn,
      liveRepo: liveOn,
      ingestCreds: {
        accessKeyFile: field(card, "accessKeyFile"),
        secretKeyFile: field(card, "secretKeyFile")
      }
    };
    if (!rem.endpoint && !rem.bucket && !rem.ingestCreds.accessKeyFile) {
      return [rem];
    }
    return [rem];
  }

  function locationCard(rem, radioName) {
    const live = !!rem.liveRepo && !rem.objectLock;
    const porter = rem.ingestCreds || {};
    const wrap = document.createElement("div");
    wrap.className = "location-card";
    wrap.innerHTML =
      "<label>Name <input data-loc=\"name\" value=\"" + esc(rem.name || "off-side") + "\"></label>" +
      "<label>Endpoint <input data-loc=\"endpoint\" placeholder=\"s3.example.com\" value=\"" + esc(rem.endpoint || "") + "\"></label>" +
      "<label>Bucket <input data-loc=\"bucket\" value=\"" + esc(rem.bucket || "") + "\"></label>" +
      "<label>Prefix <input data-loc=\"prefix\" value=\"" + esc(rem.prefix || "") + "\"></label>" +
      "<label>Access Key File <input data-loc=\"accessKeyFile\" value=\"" + esc(porter.accessKeyFile || "") + "\"></label>" +
      "<label>Secret Key File <input data-loc=\"secretKeyFile\" value=\"" + esc(porter.secretKeyFile || "") + "\"></label>" +
      "<label class=\"mode\"><input type=\"radio\" name=\"" + radioName + "\" data-loc-mode=\"locked\"" + (live ? "" : " checked") + ">" +
      "<span><strong>Locked Packs</strong><small>Unique packs. Object Lock blocks overwrite and delete. The remote is a bag of packs, not a repository you connect to.</small></span></label>" +
      "<label class=\"mode\"><input type=\"radio\" name=\"" + radioName + "\" data-loc-mode=\"live\"" + (live ? " checked" : "") + ">" +
      "<span><strong>Live Engine Repo</strong><small>Full kopia, restic, or borg. The key must be allowed to read and delete.</small></span></label>";
    return wrap;
  }

  function bindEditors(root, onChange) {
    root.querySelectorAll("input, textarea, select").forEach((el) => {
      el.oninput = onChange;
      el.onchange = onChange;
    });
  }

  let houseCfg = {};

  function patchHouse() {
    livePatch({
      selection: currentSelection(houseCfg),
      remotes: readLocations(document.getElementById("house-locations")),
      dumps: readDumps()
    });
  }

  function renderHouseLocations(remotes) {
    const el = document.getElementById("house-locations");
    el.innerHTML = "";
    const rem = remotes && remotes.length ? remotes[0] : { name: "off-side" };
    el.appendChild(locationCard(rem, "house-offside"));
    bindEditors(el, patchHouse);
  }

  function dumpCommand(d) {
    if (Array.isArray(d.command)) return d.command.join(" ");
    return d.command || "";
  }

  function readDumps() {
    const out = [];
    document.querySelectorAll("#dumps tr").forEach((tr) => {
      const name = (tr.querySelector("[data-dump='name']") || {}).value || "";
      const kind = (tr.querySelector("[data-dump='kind']") || {}).value || "";
      const command = ((tr.querySelector("[data-dump='command']") || {}).value || "").trim();
      if (!name.trim() && !command) return;
      out.push({
        name: name.trim(),
        kind: kind,
        command: command ? command.split(/\s+/) : [],
        filename: name.trim()
      });
    });
    return out;
  }

  function renderDumps(cfg) {
    const tb = document.getElementById("dumps");
    const empty = document.getElementById("dumps-empty");
    tb.innerHTML = "";
    const list = Array.isArray(cfg.dumps) ? cfg.dumps : [];
    empty.classList.toggle("hidden", list.length > 0);
    list.forEach((d) => {
      const tr = document.createElement("tr");
      tr.innerHTML =
        "<td><input data-dump=\"name\" value=\"" + esc(d.name || "") + "\"></td>" +
        "<td><select data-dump=\"kind\">" +
        ["postgres", "mysql", "mariadb", "custom"].map((k) => {
          const sel = k === (d.kind || "postgres") ? " selected" : "";
          return "<option value=\"" + k + "\"" + sel + ">" + k + "</option>";
        }).join("") +
        "</select></td>" +
        "<td><input data-dump=\"command\" spellcheck=\"false\" value=\"" + esc(dumpCommand(d)) + "\"></td>" +
        "<td><button type=\"button\" class=\"ghost dump-remove\">Remove</button></td>";
      tb.appendChild(tr);
    });
    tb.querySelectorAll("input, select").forEach((el) => {
      el.oninput = () => livePatch({ dumps: readDumps() });
      el.onchange = () => livePatch({ dumps: readDumps() });
    });
    tb.querySelectorAll(".dump-remove").forEach((btn) => {
      btn.onclick = () => {
        btn.closest("tr").remove();
        livePatch({ dumps: readDumps() });
        document.getElementById("dumps-empty").classList.toggle("hidden", tb.children.length > 0);
      };
    });
  }

  function renderBags(bags) {
    const tb = document.getElementById("bags");
    const empty = document.getElementById("bags-empty");
    tb.innerHTML = "";
    const list = Array.isArray(bags) ? bags : [];
    empty.classList.toggle("hidden", list.length > 0);
    list.forEach((b) => {
      const tr = document.createElement("tr");
      tr.className = "bag-row" + (b.id === openBagId ? " on" : "");
      tr.dataset.id = b.id;
      tr.tabIndex = 0;
      tr.innerHTML = "<td>" + esc(fmtTime(b.started) || b.id) + "</td><td>" +
        (b.parcels || (b.contents || []).length) + "</td><td>" + (b.sites || "—") + "</td>";
      tr.addEventListener("click", () => openBagDetail(b.id));
      tr.addEventListener("keydown", (e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          openBagDetail(b.id);
        }
      });
      tb.appendChild(tr);
    });
  }

  function restoreKindLabel(it) {
    if (it.sequence) return '<span class="badge warn">Sequence</span>';
    if (it.restorable) return '<span class="badge">Beside</span>';
    return '<span class="badge">Not yet</span>';
  }

  function renderBagDetail(bag) {
    openBag = bag;
    openBagId = bag.id;
    const pane = document.getElementById("bag-detail");
    pane.classList.remove("hidden");
    document.getElementById("bag-title").textContent = "Inside " + (fmtTime(bag.started) || bag.id);
    document.getElementById("bag-lede").textContent =
      "Tick a container or a database, or restore the entire bag. Sequence rows are control-plane steps, not a live-dir write.";
    const tb = document.getElementById("bag-contents");
    tb.innerHTML = "";
    let anySequence = false;
    (bag.contents || []).forEach((it) => {
      if (it.sequence) anySequence = true;
      const tr = document.createElement("tr");
      const canPick = it.restorable || it.sequence;
      tr.innerHTML = "<td><input type=\"checkbox\" data-item=\"" + esc(it.id) + "\"" +
        (canPick ? "" : " disabled") + "></td><td>" + esc(it.name) +
        (it.note ? "<div class=\"hint\">" + esc(it.note) + "</div>" : "") +
        "</td><td>" + esc(it.kind) + "</td><td>" + restoreKindLabel(it) + "</td>";
      tb.appendChild(tr);
    });
    document.getElementById("cp-sequence").classList.toggle("hidden", !anySequence);
    const tgt = document.getElementById("restore-target");
    if (!tgt.value) {
      tgt.placeholder = "restore/" + bag.id;
    }
    document.querySelectorAll(".bag-row").forEach((row) => {
      row.classList.toggle("on", row.dataset.id === bag.id);
    });
  }

  async function openBagDetail(id) {
    const bag = await api("/v1/bags/" + encodeURIComponent(id));
    renderBagDetail(bag);
    showView("backups");
  }

  async function restoreBag(all) {
    if (!openBag) return;
    const msg = document.getElementById("restore-msg");
    let items = ["all"];
    if (!all) {
      items = [];
      document.querySelectorAll("#bag-contents [data-item]:checked").forEach((el) => {
        items.push(el.dataset.item);
      });
      if (!items.length) {
        msg.textContent = "Tick at least one parcel, or restore the entire bag.";
        return;
      }
    }
    const target = document.getElementById("restore-target").value;
    let dumpMode = "new";
    const dumpRadio = document.querySelector("#dump-mode input[name=\"dump-mode\"]:checked");
    if (dumpRadio) dumpMode = dumpRadio.value;
    try {
      const out = await api("/v1/restore", {
        method: "POST",
        body: JSON.stringify({ bagId: openBag.id, items: items, target: target, "dumpMode": dumpMode })
      });
      const restored = (out.restored || []).join(", ") || "none";
      const skipped = (out.skipped || []).join("; ");
      msg.textContent = "Wrote beside " + out.target + ". Restored: " + restored +
        (skipped ? ". Skipped: " + skipped : "");
      if (out.sequence && out.sequence.length) {
        document.getElementById("cp-sequence").classList.remove("hidden");
      }
    } catch (err) {
      msg.textContent = String(err.message || err);
    }
  }

  async function boot() {
    const status = await api("/v1/status");
    const cfg = await api("/v1/config");
    const bags = await api("/v1/bags");
    const flags = await api("/v1/anomalies");
    showApp();
    const last = fmtTime(status.lastAt);
    document.getElementById("status-line").textContent =
      (status.copy || "Local bag first.") +
      " Engine " + status.engine +
      (last ? " · last run " + last : " · no run yet") +
      (status.lastErr ? " · " + status.lastErr : "");
    renderBags(bags);
    if (openBagId) {
      const still = (Array.isArray(bags) ? bags : []).some((b) => b.id === openBagId);
      if (still) {
        openBagDetail(openBagId).catch(() => {});
      }
    }
    const ul = document.getElementById("flags");
    ul.innerHTML = "";
    const flagList = Array.isArray(flags) ? flags : [];
    if (!flagList.length) {
      ul.innerHTML = "<li>Quiet. Every bag that should be home, is.</li>";
    } else {
      flagList.forEach((f) => {
        const li = document.createElement("li");
        li.innerHTML = "<strong>" + esc(f.Title) + "</strong><div>" + esc(f.Detail) + "</div>";
        ul.appendChild(li);
      });
    }
    houseCfg = cfg;
    document.querySelectorAll("[data-sel]").forEach((el) => {
      el.checked = !!cfg.selection && !!cfg.selection[el.dataset.sel];
      el.onchange = patchHouse;
    });
    const inc = document.getElementById("include-containers");
    const skip = document.getElementById("skip-containers");
    const ns = document.getElementById("namespaces");
    const compose = document.getElementById("compose-projects");
    const lxc = document.getElementById("lxc-names");
    const skipLxc = document.getElementById("skip-lxc");
    const hosts = document.getElementById("host-paths");
    inc.value = ((cfg.selection && cfg.selection.containers) || []).join("\n");
    skip.value = ((cfg.selection && cfg.selection.skipContainers) || []).join("\n");
    ns.value = ((cfg.selection && cfg.selection.namespaces) || []).join("\n");
    compose.value = ((cfg.selection && cfg.selection.composeProjects) || []).join("\n");
    lxc.value = ((cfg.selection && cfg.selection.lxcNames) || []).join("\n");
    skipLxc.value = ((cfg.selection && cfg.selection.skipLxc) || []).join("\n");
    hosts.value = ((cfg.selection && cfg.selection.hostPaths) || []).join("\n");
    inc.oninput = skip.oninput = ns.oninput = compose.oninput = lxc.oninput = skipLxc.oninput = hosts.oninput = patchHouse;
    renderDumps(cfg);
    document.querySelectorAll("[data-sched]").forEach((el) => {
      el.value = (cfg.schedule && cfg.schedule[el.dataset.sched]) || "";
      el.oninput = () => {
        const schedule = Object.assign({}, cfg.schedule);
        schedule[el.dataset.sched] = el.value;
        livePatch({ schedule });
      };
    });
    renderHouseLocations(cfg.remotes || []);
  }

  document.getElementById("run-backup").addEventListener("click", async () => {
    await api("/v1/backup", { method: "POST", body: "{}" });
    document.getElementById("status-line").textContent = "Bag run started.";
    for (let i = 0; i < 40; i++) {
      const st = await api("/v1/status");
      if (!st.running) break;
      await new Promise((r) => setTimeout(r, 150));
    }
    await boot();
    showView("backups");
    const bags = await api("/v1/bags");
    if (Array.isArray(bags) && bags[0] && bags[0].id) {
      await openBagDetail(bags[0].id);
    }
  });

  document.getElementById("restore-selected").addEventListener("click", () => restoreBag(false));
  document.getElementById("restore-all").addEventListener("click", () => restoreBag(true));
  document.getElementById("add-dump").addEventListener("click", () => {
    const tb = document.getElementById("dumps");
    const tr = document.createElement("tr");
    tr.innerHTML =
      "<td><input data-dump=\"name\" placeholder=\"appdb\"></td>" +
      "<td><select data-dump=\"kind\">" +
      "<option value=\"postgres\" selected>postgres</option>" +
      "<option value=\"mysql\">mysql</option>" +
      "<option value=\"mariadb\">mariadb</option>" +
      "<option value=\"custom\">custom</option></select></td>" +
      "<td><input data-dump=\"command\" spellcheck=\"false\" placeholder=\"pg_dump -Fc app\"></td>" +
      "<td><button type=\"button\" class=\"ghost dump-remove\">Remove</button></td>";
    tb.appendChild(tr);
    document.getElementById("dumps-empty").classList.add("hidden");
    tr.querySelectorAll("input, select").forEach((el) => {
      el.oninput = () => livePatch({ dumps: readDumps() });
      el.onchange = () => livePatch({ dumps: readDumps() });
    });
    tr.querySelector(".dump-remove").onclick = () => {
      tr.remove();
      livePatch({ dumps: readDumps() });
      document.getElementById("dumps-empty").classList.toggle("hidden", tb.children.length > 0);
    };
    tr.querySelector("[data-dump='name']").focus();
  });

  function fmtTime(t) {
    if (!t) return "";
    const s = String(t);
    if (s.indexOf("0001-") === 0) return "";
    const d = new Date(s);
    if (!isNaN(d.getTime())) {
      return d.toLocaleString();
    }
    return s;
  }

  function esc(s) {
    return String(s).replace(/[&<>"']/g, (c) => ({
      "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"
    }[c]));
  }

  if (token) {
    boot().catch(showGate);
  } else {
    showGate();
  }
})();
