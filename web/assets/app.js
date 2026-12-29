/* Drug Recall & NSQ Alert Subscriber — the local interface.
 *
 * Every rule and every match lives in the Go package behind /api. This file
 * reads the answers and draws them; it works nothing out for itself, so there
 * is no second copy of the matching logic to drift out of step with the one
 * that is tested. Counts the user types are sent as plain strings and parsed by
 * the same Go parser the rest of the tool uses.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * product name or a note is whatever the operator typed, and it goes into the
 * page as text and never as markup. No sizing or colour is set through an inline
 * style, so the strict content-security policy stays strict. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var n = document.createElement(tag);
    if (className) n.className = className;
    if (text !== undefined && text !== null && text !== "") n.textContent = String(text);
    return n;
  }
  function clear(n) { while (n.firstChild) n.removeChild(n.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function val(id) { var n = byId(id); return n ? n.value.trim() : ""; }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
    if (message) window.scrollTo(0, 0);
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var opt = { method: method, headers: {} };
    if (body !== undefined) { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
    return fetch(path, opt).then(function (res) {
      var type = res.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!res.ok) throw new Error("the tool returned " + res.status);
        return res.text();
      }
      return res.json().then(function (p) {
        if (!res.ok) throw new Error((p && p.error) || ("the tool returned " + res.status));
        return p;
      });
    });
  }

  function dl(dt, dd) {
    var d = el("div");
    d.appendChild(el("dt", null, dt));
    d.appendChild(el("dd", null, dd || "—"));
    return d;
  }

  var state = null;

  /* ---------- tabs ---------- */
  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      var p = byId("panel-" + b.getAttribute("data-tab"));
      if (p) p.hidden = !on;
    });
    flash("");
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });

  /* ---------- load + render everything ---------- */
  function load() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      renderChrome();
      renderAlerts();
      renderStock();
      renderLists();
      renderQuarantine();
      renderData();
    }).catch(fail);
  }

  function renderChrome() {
    byId("data-file").textContent = state.dataFile;
    var full = byId("data-file-full");
    if (full) full.textContent = state.dataFile;
  }

  function option(value, label) {
    var o = el("option", null, label);
    o.value = value; // trap 12: every option carries an explicit value
    return o;
  }

  /* ---------- alerts ---------- */
  function renderAlerts() {
    var cov = state.coverage;
    var box = byId("coverage");
    clear(box);
    box.className = "coverage";
    if (cov.activeLists === 0 || cov.stockItems === 0) box.className = "coverage block";
    else if (cov.stale) box.className = "coverage warn";
    box.appendChild(el("span", null, cov.message));
    if (cov.stale && cov.latest) {
      box.appendChild(el("span", "stale", "Your newest list was issued " + cov.latest +
        ", more than " + cov.staleDays + " days ago. Import the latest CDSCO lists before relying on a clean result."));
    }

    var matches = state.matches || [];
    var counts = { batch: 0, product: 0, watch: 0 };
    matches.forEach(function (m) { counts[m.level] = (counts[m.level] || 0) + 1; });
    var cs = byId("alert-counts");
    clear(cs);
    cs.appendChild(countCard("red", counts.batch, "Your batch recalled"));
    cs.appendChild(countCard("amber", counts.product, "Product recalled, check batch"));
    cs.appendChild(countCard("grey", counts.watch, "Worth a look"));

    var list = byId("matches");
    clear(list);
    if (matches.length === 0) {
      list.appendChild(el("p", "empty", cov.activeLists === 0 || cov.stockItems === 0 ?
        "Nothing to match yet." :
        "No stock you recorded is named in the lists you imported. Read the note below before treating this as all-clear."));
      return;
    }
    matches.forEach(function (m) { list.appendChild(matchCard(m)); });
  }

  function countCard(cls, n, label) {
    var c = el("div", "c " + cls);
    c.appendChild(el("div", "n", n));
    c.appendChild(el("div", "l", label));
    return c;
  }

  function levelName(level, lookalike) {
    if (level === "batch") return "Your batch is recalled";
    if (level === "product") return "A product you stock is recalled";
    return lookalike ? "Possible look-alike — check" : "Worth a look";
  }
  function levelChip(level, lookalike) {
    if (level === "batch") return chip("red", "batch match");
    if (level === "product") return chip("amber", "product match");
    return chip("grey", lookalike ? "look-alike" : "watch");
  }
  function chip(cls, text) { return el("span", "chip " + cls, text); }

  function matchCard(m) {
    var card = el("div", "match " + m.level);
    var head = el("div", "head");
    head.appendChild(el("span", "name", m.product || m.molecule || "(unnamed stock)"));
    if (m.molecule && m.product) head.appendChild(el("span", "mol", m.molecule));
    head.appendChild(levelChip(m.level, m.lookalike));
    card.appendChild(head);

    if (m.why && m.why.length) {
      var why = el("ul", "why");
      m.why.forEach(function (w) { why.appendChild(el("li", null, w)); });
      card.appendChild(why);
    }
    if (m.caution) card.appendChild(el("p", "caution", m.caution));

    var ab = el("div", "alertbox");
    ab.appendChild(el("strong", null, "On the list: ") );
    ab.appendChild(document.createTextNode((m.listRef || "(list)") + " · " + sourceLabel(m.source)));
    var d = el("dl");
    d.appendChild(dl("Product on list", m.alert.product));
    d.appendChild(dl("Batch", m.alert.batch));
    d.appendChild(dl("Maker on list", m.alert.maker));
    d.appendChild(dl("Reason", m.alert.reason));
    if (m.alert.published) d.appendChild(dl("Published", m.alert.published));
    ab.appendChild(d);
    card.appendChild(ab);

    var row = el("div", "btnrow");
    var btn = el("button", "btn primary", "Quarantine this");
    btn.type = "button";
    btn.addEventListener("click", function () { startQuarantineFrom(m); });
    row.appendChild(btn);
    card.appendChild(row);
    return card;
  }

  function sourceLabel(code) {
    var found = (state.sources || []).filter(function (s) { return s.code === code; })[0];
    return found ? found.label : code;
  }

  /* ---------- stock ---------- */
  function renderStock() {
    fillSelect(byId("q-stock"), [option("", "— type the details below —")].concat(
      (state.stock || []).map(function (s) { return option(s.id, (s.product || s.molecule) + (s.maker ? " · " + s.maker : "")); })));

    var list = byId("stock-list");
    clear(list);
    if (!state.stock || state.stock.length === 0) {
      list.appendChild(el("p", "empty", "No stock recorded yet. Add the medicines you carry above, or import a CSV below."));
      return;
    }
    state.stock.forEach(function (s) { list.appendChild(stockCard(s)); });
  }

  function stockCard(s) {
    var card = el("div", "rowcard");
    var top = el("div", "top");
    top.appendChild(el("span", "name", s.product || s.molecule));
    if (s.molecule && s.product) top.appendChild(el("span", "mol", s.molecule));
    top.appendChild(el("span", "sp"));
    var edit = el("button", "act", "Edit"); edit.type = "button";
    edit.addEventListener("click", function () { editStock(s); });
    var del = el("button", "act danger", "Remove"); del.type = "button";
    del.addEventListener("click", function () { removeStock(s); });
    top.appendChild(edit); top.appendChild(del);
    card.appendChild(top);

    var d = el("dl");
    d.appendChild(dl("Maker", s.maker));
    d.appendChild(dl("Batches on hand", (s.batches || []).join(", ")));
    d.appendChild(dl("Units", s.qty ? String(s.qty) : "not tracked"));
    if (s.note) d.appendChild(dl("Note", s.note));
    card.appendChild(d);
    return card;
  }

  function editStock(s) {
    byId("s-id").value = s.id;
    byId("s-product").value = s.product || "";
    byId("s-molecule").value = s.molecule || "";
    byId("s-maker").value = s.maker || "";
    byId("s-qty").value = s.qty ? String(s.qty) : ""; // plain digits, reads back through the parser
    byId("s-batches").value = (s.batches || []).join("; ");
    byId("s-note").value = s.note || "";
    show("stock");
    byId("s-product").focus();
  }

  byId("stock-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var body = {
      id: byId("s-id").value,
      product: val("s-product"), molecule: val("s-molecule"), maker: val("s-maker"),
      qty: val("s-qty"), note: val("s-note"),
      batches: val("s-batches").split(";").map(function (x) { return x.trim(); }).filter(Boolean)
    };
    api("PUT", "api/stock", body).then(function () {
      byId("stock-form").reset(); byId("s-id").value = "";
      flash("Saved.", "ok");
      return load();
    }).catch(fail);
  });
  byId("s-clear").addEventListener("click", function () { byId("s-id").value = ""; });

  function removeStock(s) {
    if (!window.confirm("Remove " + (s.product || s.molecule) + " from your stock list? The quarantine log keeps its own copy of anything already recorded.")) return;
    api("DELETE", "api/stock?id=" + encodeURIComponent(s.id)).then(function () {
      flash("Removed.", "ok"); return load();
    }).catch(fail);
  }

  byId("stock-import-run").addEventListener("click", function () {
    var f = byId("stock-file").files[0];
    if (!f) { flash("Choose a CSV file first.", "bad"); return; }
    f.text().then(function (text) {
      return fetch("api/stock.csv?mode=" + encodeURIComponent(byId("stock-import-mode").value),
        { method: "POST", headers: { "Content-Type": "text/csv" }, body: text });
    }).then(jsonOrThrow).then(function (r) {
      reportInto("stock-import-report", "Imported " + r.imported + " item(s).", r.warnings);
      return load();
    }).catch(fail);
  });

  /* ---------- recall lists ---------- */
  function renderLists() {
    fillSelect(byId("l-source"), (state.sources || []).map(function (s) { return option(s.code, s.label); }));
    fillSelect(byId("l-supersedes"), [option("", "— no, it is a new list —")].concat(
      (state.lists || []).map(function (l) { return option(l.id, l.reference); })));
    fillSelect(byId("q-alertsource"), [option("", "— none —")].concat(
      (state.sources || []).map(function (s) { return option(s.code, s.label); })));

    var box = byId("lists");
    clear(box);
    if (!state.lists || state.lists.length === 0) {
      box.appendChild(el("p", "empty", "No lists imported yet."));
      return;
    }
    state.lists.forEach(function (l) { box.appendChild(listCard(l)); });
  }

  function listCard(l) {
    var card = el("div", "rowcard" + (l.active ? "" : " inactive"));
    var top = el("div", "top");
    top.appendChild(el("span", "name", l.reference));
    top.appendChild(l.active ? chip("green", "active") : chip("grey", "superseded"));
    top.appendChild(el("span", "sp"));
    var del = el("button", "act danger", "Remove"); del.type = "button";
    del.addEventListener("click", function () { removeList(l); });
    top.appendChild(del);
    card.appendChild(top);

    var d = el("dl");
    d.appendChild(dl("Source", sourceLabel(l.source)));
    d.appendChild(dl("Rows", String((l.entries || []).length)));
    d.appendChild(dl("Issued", l.issued || "not given"));
    d.appendChild(dl("Imported", l.importedAt));
    card.appendChild(d);
    if (!l.active && l.supersededBy) {
      var by = refOf(l.supersededBy);
      card.appendChild(el("p", "tag-super", "Replaced by: " + by + " — kept for the record, not matched."));
    }
    return card;
  }
  function refOf(id) {
    var f = (state.lists || []).filter(function (l) { return l.id === id; })[0];
    return f ? f.reference : id;
  }

  byId("l-import").addEventListener("click", function () {
    var f = byId("l-file").files[0];
    var pasted = byId("l-csv").value.trim();
    var run = function (csv) {
      if (!csv.trim()) { flash("Choose a CSV file or paste the rows first.", "bad"); return; }
      api("POST", "api/list", {
        source: byId("l-source").value,
        reference: val("l-reference"),
        issued: byId("l-issued").value,
        supersedes: byId("l-supersedes").value,
        csv: csv
      }).then(function (r) {
        reportInto("list-import-report", "Imported " + r.rows + " row(s) into \u201c" + r.list.reference + "\u201d.", r.warnings);
        byId("l-csv").value = ""; byId("l-reference").value = ""; byId("l-file").value = "";
        return load();
      }).catch(fail);
    };
    if (f) { f.text().then(run).catch(fail); } else { run(pasted); }
  });

  function removeList(l) {
    if (!window.confirm("Remove the list \u201c" + l.reference + "\u201d? Any list it replaced becomes active again.")) return;
    api("DELETE", "api/list?id=" + encodeURIComponent(l.id)).then(function () {
      flash("Removed.", "ok"); return load();
    }).catch(fail);
  }

  /* ---------- quarantine ---------- */
  function renderQuarantine() {
    fillSelect(byId("q-action"), (state.actions || []).map(function (a) { return option(a.code, a.label); }));
    fillSelect(byId("q-supersedes"), [option("", "— no, it is a new entry —")].concat(
      (state.quarantine || []).map(function (e) {
        return option(String(e.index), "#" + e.index + " " + e.action + " " + (e.product || "") + " " + (e.batch || ""));
      })));

    var vb = byId("verify-bar");
    clear(vb);
    if (state.chainBreak < 0) {
      vb.className = "verifybar";
      vb.textContent = "Chain intact — every one of the " + (state.quarantine || []).length + " entr" +
        ((state.quarantine || []).length === 1 ? "y" : "ies") + " verifies.";
    } else {
      vb.className = "verifybar broken";
      vb.textContent = "CHAIN BROKEN at entry " + state.chainBreak +
        ": the data file has been changed outside this tool. The log can no longer be trusted — restore your backup.";
    }

    var stateBox = byId("q-state");
    clear(stateBox);
    var qs = state.qState || [];
    if (qs.length === 0) stateBox.appendChild(el("p", "empty", "Nothing quarantined or released yet."));
    else qs.forEach(function (s) { stateBox.appendChild(qStatusCard(s)); });

    var logBox = byId("q-log");
    clear(logBox);
    var log = state.quarantine || [];
    if (log.length === 0) logBox.appendChild(el("p", "empty", "The log is empty."));
    else log.forEach(function (e) { logBox.appendChild(qLogCard(e)); });
  }

  function qStatusCard(s) {
    var card = el("div", "rowcard");
    var top = el("div", "top");
    top.appendChild(el("span", "name", (s.product || "(product)") + (s.batch ? " · batch " + s.batch : "")));
    top.appendChild(s.status === "quarantine" ? chip("red", "quarantined") : chip("green", "released"));
    if (s.corrected) top.appendChild(el("span", "tag-correct", "corrected"));
    card.appendChild(top);
    var d = el("dl");
    d.appendChild(dl("Maker", s.maker));
    d.appendChild(dl("Units", s.qty ? String(s.qty) : "—"));
    d.appendChild(dl("As of", s.asOf || "—"));
    d.appendChild(dl("Set by entry", "#" + s.entryIdx));
    card.appendChild(d);
    return card;
  }

  function qLogCard(e) {
    var card = el("div", "rowcard");
    var top = el("div", "top");
    top.appendChild(el("span", "name", "#" + e.index + " · " + e.action));
    top.appendChild(el("span", "mol", e.product + (e.batch ? " · " + e.batch : "")));
    if (e.supersedes >= 0) top.appendChild(el("span", "tag-correct", "corrects #" + e.supersedes));
    card.appendChild(top);
    var d = el("dl");
    d.appendChild(dl("Units", e.qty ? String(e.qty) : "—"));
    d.appendChild(dl("Acted on", e.actedOn || "—"));
    d.appendChild(dl("Recorded", e.recordedAt));
    d.appendChild(dl("Operator", e.operator));
    d.appendChild(dl("Answers recall", e.alertRef));
    d.appendChild(dl("Reason", e.alertReason));
    if (e.note) d.appendChild(dl("Note", e.note));
    d.appendChild(dl("Entry hash", (e.hash || "").slice(0, 16) + "\u2026"));
    card.appendChild(d);
    return card;
  }

  function startQuarantineFrom(m) {
    show("quarantine");
    byId("q-action").value = "quarantine";
    byId("q-stock").value = m.stockId || "";
    byId("q-product").value = m.product || "";
    byId("q-maker").value = m.maker || "";
    byId("q-batch").value = m.alert.batch || "";
    byId("q-alertsource").value = m.source || "";
    byId("q-alertref").value = m.listRef || "";
    byId("q-reason").value = m.alert.reason || "";
    byId("q-acted").value = state.today || "";
    byId("q-qty").focus();
  }

  byId("q-stock").addEventListener("change", function () {
    var id = byId("q-stock").value;
    var s = (state.stock || []).filter(function (x) { return x.id === id; })[0];
    if (s) {
      byId("q-product").value = s.product || "";
      byId("q-maker").value = s.maker || "";
      if (!byId("q-batch").value && (s.batches || []).length) byId("q-batch").value = s.batches[0];
    }
  });

  byId("q-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var sup = byId("q-supersedes").value;
    var body = {
      action: byId("q-action").value,
      actedOn: dateObj(byId("q-acted").value),
      stockId: byId("q-stock").value,
      product: val("q-product"), maker: val("q-maker"), batch: val("q-batch"),
      qty: val("q-qty"),
      alertSource: byId("q-alertsource").value,
      alertRef: val("q-alertref"), alertReason: val("q-reason"),
      operator: val("q-operator"), note: val("q-note"),
      supersedes: sup === "" ? -1 : parseInt(sup, 10)
    };
    api("POST", "api/quarantine", body).then(function () {
      byId("q-form").reset();
      flash("Entry added to the register.", "ok");
      return load();
    }).catch(fail);
  });
  byId("q-print").addEventListener("click", function () { window.print(); });

  // The date inputs send yyyy-mm-dd; the Go Date is {year,month,day}. "" means
  // the zero date, which the server reads as no date.
  function dateObj(s) {
    if (!s) return { year: 0, month: 0, day: 0 };
    var p = s.split("-");
    return { year: parseInt(p[0], 10), month: parseInt(p[1], 10), day: parseInt(p[2], 10) };
  }

  /* ---------- data & settings ---------- */
  function renderData() {
    byId("p-stale").value = state.params ? String(state.params.staleDays) : "45";
  }
  byId("params-save").addEventListener("click", function () {
    api("PUT", "api/params", { staleDays: val("p-stale") }).then(function () {
      flash("Saved.", "ok"); return load();
    }).catch(fail);
  });
  byId("backup-run").addEventListener("click", function () {
    var f = byId("backup-file").files[0];
    if (!f) { flash("Choose a backup JSON file first.", "bad"); return; }
    f.text().then(function (text) {
      return fetch("api/register.json", { method: "POST", headers: { "Content-Type": "application/json" }, body: text });
    }).then(jsonOrThrow).then(function () {
      flash("Restored from backup.", "ok"); return load();
    }).catch(fail);
  });

  /* ---------- small shared bits ---------- */
  function fillSelect(sel, options) {
    if (!sel) return;
    var prev = sel.value;
    clear(sel);
    options.forEach(function (o) { sel.appendChild(o); });
    // keep the previous choice if it still exists
    for (var i = 0; i < sel.options.length; i++) { if (sel.options[i].value === prev) { sel.value = prev; break; } }
  }

  function reportInto(id, message, warnings) {
    var box = byId(id);
    clear(box);
    box.className = "report" + (warnings && warnings.length ? "" : " ok");
    box.appendChild(el("p", null, message));
    if (warnings && warnings.length) {
      box.appendChild(el("p", null, "Check these — the import went ahead without them:"));
      var ul = el("ul", "warn-list");
      warnings.forEach(function (w) { ul.appendChild(el("li", null, w)); });
      box.appendChild(ul);
    }
    flash(message, "ok");
  }

  function jsonOrThrow(res) {
    return res.json().then(function (p) {
      if (!res.ok) throw new Error((p && p.error) || ("the tool returned " + res.status));
      return p;
    });
  }

  load();
})();
