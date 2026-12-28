/* WhatsApp Catalog to Storefront Importer — the local interface.
 *
 * Every rule (price parsing, stock flags, phone numbers, readiness) lives in the
 * Go code behind /api. This file draws the answers. Everything from the
 * catalogue file goes into the page with textContent, never as markup. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().catch(function () { throw new Error("the tool returned " + response.status); }).then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  var state = null;

  /* ---------- tabs ---------- */
  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });

  function when(stamp) {
    if (!stamp) return "never";
    var d = new Date(stamp);
    return isNaN(d) ? stamp : d.toLocaleString(undefined, { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });
  }

  function problemList(items, cls) {
    var ul = el("ul", cls);
    items.forEach(function (p) {
      var li = el("li");
      li.appendChild(el("strong", "", p.line ? "Line " + p.line + (p.id ? " (" + p.id + ")" : "") + ": " : "File: "));
      li.appendChild(document.createTextNode(p.problem));
      ul.appendChild(li);
    });
    return ul;
  }

  /* ---------- import ---------- */
  byId("template").addEventListener("click", function () {
    var head = "id,title,description,availability,price,sale_price,image_link,brand,inventory\n";
    var a = el("a");
    a.href = URL.createObjectURL(new Blob([head], { type: "text/csv" }));
    a.download = "catalogue-template.csv";
    document.body.appendChild(a); a.click(); a.remove();
  });

  byId("do-import").addEventListener("click", function () {
    var input = byId("file"), f = input.files && input.files[0], box = byId("import-report");
    clear(box);
    if (!f) { flash("Choose your catalogue file first.", "bad"); return; }
    if (f.size > 7 * 1024 * 1024) { flash("That file is over 7 MB: this tool reads catalogues up to that size.", "bad"); return; }
    if (state && state.products.length && !window.confirm("Importing replaces the " + state.products.length + " products now in the list. Continue?")) return;
    f.text().then(function (text) {
      return api("POST", "api/import", { file: f.name, text: text });
    }).then(function (out) {
      state = out.state; draw();
      var r = out.result;
      if (!out.applied) {
        flash("Nothing was imported: the file has " + r.problems.length + " problem(s). Fix them and import again.", "bad");
        box.appendChild(el("h3", "sub", "Problems — fix these in the file"));
        box.appendChild(problemList(r.problems, "bad-list"));
      } else {
        flash("Imported " + r.products.length + " products from " + f.name + ".", "ok");
        var c = out.changes;
        if (c.retired.length) {
          box.appendChild(el("h3", "sub", "No longer in the file — their links now say “no longer listed”"));
          var ul = el("ul", "warn-list");
          c.retired.forEach(function (x) { ul.appendChild(el("li", "", x.title + " (" + x.id + ")")); });
          box.appendChild(ul);
        }
        if (c.flagsDropped.length) {
          box.appendChild(el("h3", "sub", "Your own stock flags replaced by the file"));
          var ul2 = el("ul", "warn-list");
          c.flagsDropped.forEach(function (x) { ul2.appendChild(el("li", "", x)); });
          box.appendChild(ul2);
        }
        if (c.restored.length) box.appendChild(el("p", "hint", "Back in the catalogue: " + c.restored.join(", ")));
      }
      if (r.warnings.length) {
        box.appendChild(el("h3", "sub", "Warnings — imported, but check these"));
        box.appendChild(problemList(r.warnings, "warn-list"));
      }
      if (r.ignoredColumns.length) box.appendChild(el("p", "hint", "Columns not used by the storefront: " + r.ignoredColumns.join(", ")));
    }).catch(fail);
  });

  /* ---------- products ---------- */
  var FLAGS = [["", "Use the file's flag"], ["in_stock", "In stock"], ["out_of_stock", "Out of stock"], ["preorder", "Made to order"], ["unknown", "Stock to be confirmed"]];

  function chip(stock, label) { return el("span", "chip " + ({ in_stock: "green", out_of_stock: "red" }[stock] || "amber"), label); }

  function drawProducts() {
    var list = byId("product-list");
    clear(list);
    byId("products-empty").hidden = state.products.length > 0;
    byId("stock-asof").textContent = state.products.length ? "Stock flags last changed " + when(state.stockAsOf) + ". The storefront prints this date." : "";
    var counts = { in_stock: 0, out_of_stock: 0, preorder: 0, unknown: 0 };
    state.products.forEach(function (p) { counts[p.stock]++; });
    var cbox = byId("stock-counts"); clear(cbox);
    if (state.products.length) {
      [["in_stock", "In stock", "green"], ["preorder", "Made to order", "amber"], ["unknown", "To be confirmed", "amber"], ["out_of_stock", "Out of stock", "red"]].forEach(function (c) {
        var d = el("div", "c " + c[2]); d.appendChild(el("div", "n", counts[c[0]])); d.appendChild(el("div", "l", c[1])); cbox.appendChild(d);
      });
    }
    state.products.forEach(function (p) {
      var row = el("div", "prow");
      var info = el("div", "pinfo");
      info.appendChild(el("div", "pt", p.title));
      info.appendChild(el("div", "pid", "id " + p.id + " · line " + p.line + (p.quantity !== undefined && p.quantity !== null ? " · quantity " + p.quantity : "")));
      row.appendChild(info);
      var price = el("div", "pprice");
      if (p.wasText) price.appendChild(el("s", "", p.wasText));
      price.appendChild(el("span", "", " " + p.priceText));
      row.appendChild(price);
      var st = el("div", "pstock");
      st.appendChild(chip(p.stock, p.stockLabel));
      if (p.few) st.appendChild(el("span", "chip amber", "Few left"));
      if (p.flag) st.appendChild(el("span", "pid", "your flag; file says " + labelOf(p.fileStock)));
      row.appendChild(st);
      var sel = el("select");
      sel.setAttribute("aria-label", "Stock flag for " + p.title);
      FLAGS.forEach(function (f) { var o = el("option", "", f[1]); o.value = f[0]; sel.appendChild(o); });
      sel.value = p.flag || "";
      sel.addEventListener("change", function () {
        api("PUT", "api/flag", { id: p.id, flag: sel.value }).then(function (s) { state = s; draw(); flash("Stock flag for " + p.title + " saved. Download the storefront again to publish it.", "ok"); }).catch(fail);
      });
      row.appendChild(sel);
      list.appendChild(row);
    });
    var rl = byId("retired-list"); clear(rl);
    if (!state.retired.length) rl.appendChild(el("p", "empty", "None."));
    else {
      var ul = el("ul", "plain");
      state.retired.forEach(function (r) { ul.appendChild(el("li", "", "p/" + r.slug + ".html — " + r.title + " (id " + r.id + "), retired " + when(r.retiredAt))); });
      rl.appendChild(ul);
    }
  }
  function labelOf(stock) { for (var i = 0; i < FLAGS.length; i++) if (FLAGS[i][0] === stock) return FLAGS[i][1]; return stock; }

  /* ---------- settings ---------- */
  function fillSettings() {
    var s = state.settings;
    byId("s-name").value = s.storeName || "";
    byId("s-country").value = s.country;
    byId("s-phone").value = s.whatsapp || "";
    byId("s-low").value = s.lowStockAt;
    byId("s-url").value = s.baseURL || "";
    byId("s-about").value = s.about || "";
    byId("s-invoice").checked = !!s.invoiceFields;
    byId("s-country").disabled = state.products.length > 0;
    byId("s-country").title = state.products.length ? "Clear the product list (Build the storefront tab) to change the country: prices are in " + state.currency : "";
  }

  function drawPhone() {
    var box = byId("phone-result"); clear(box);
    var ph = state.phone;
    if (!state.settings.whatsapp) return;
    if (!ph.ok) { box.appendChild(el("p", "flash-inline bad", ph.error)); return; }
    var d = el("div", "verdict " + (ph.warning ? "unknown" : "yes"));
    d.appendChild(el("div", "k", "Orders will go to"));
    d.appendChild(el("div", "v", ph.display));
    if (ph.warning) d.appendChild(el("div", "sub", ph.warning));
    var p = el("p", "sub");
    p.appendChild(document.createTextNode("Tap this on your phone; it should open your own WhatsApp Business chat: "));
    var a = el("a", "", "test the order link");
    a.href = ph.testLink; a.target = "_blank"; a.rel = "noopener";
    p.appendChild(a);
    d.appendChild(p);
    box.appendChild(d);
  }

  function drawRules() {
    var box = byId("rules"); clear(box);
    box.appendChild(el("h3", "sub", "Rules this tool follows or points to"));
    ["chat", "invoice", "commerce"].forEach(function (k) {
      var r = state.rules[k], p = el("p", "hint");
      p.appendChild(document.createTextNode(r.text + " "));
      var a = el("a", "", "Source"); a.href = r.source; a.rel = "noopener noreferrer"; a.target = "_blank";
      p.appendChild(a);
      p.appendChild(document.createTextNode(" (read " + r.checked + ")."));
      box.appendChild(p);
    });
  }

  byId("settings-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var low = byId("s-low").value.trim();
    if (!/^[0-9]+$/.test(low)) { flash("“Few left” must be a whole number (0 for never).", "bad"); return; }
    api("PUT", "api/settings", {
      storeName: byId("s-name").value, country: byId("s-country").value, whatsapp: byId("s-phone").value,
      baseURL: byId("s-url").value, about: byId("s-about").value, invoiceFields: byId("s-invoice").checked, lowStockAt: Number(low)
    }).then(function (s) { state = s; draw(); flash("Settings saved.", "ok"); }).catch(fail);
  });

  /* ---------- storefront ---------- */
  function drawStore() {
    var ul = byId("checks"); clear(ul);
    var previewOK = true, zipOK = true, why = [];
    state.checks.forEach(function (c) {
      var li = el("li", c.ok ? "ok" : "no");
      li.appendChild(el("span", "mark", c.ok ? "✓" : "✗"));
      li.appendChild(document.createTextNode(" " + c.text));
      ul.appendChild(li);
      if (!c.ok) { zipOK = false; why.push(c.text); if (!c.zipOnly) previewOK = false; }
    });
    toggle(byId("preview"), previewOK);
    toggle(byId("download"), zipOK);
    byId("build-why").textContent = zipOK ? "" : "The download stays off until every check above passes." + (previewOK ? " The preview works already." : "");
    var sl = byId("share-list"); clear(sl);
    var linked = state.products.filter(function (p) { return p.link; });
    if (!linked.length) sl.appendChild(el("p", "empty", state.products.length ? "Set the web address in Store settings to get each product's link." : "No products yet."));
    else {
      var list = el("ul", "plain links");
      linked.forEach(function (p) {
        var li = el("li");
        li.appendChild(el("span", "pt", p.title + " "));
        li.appendChild(el("code", "", p.link));
        list.appendChild(li);
      });
      sl.appendChild(list);
      sl.appendChild(el("p", "hint", "These addresses work once you have uploaded the folder to that web address."));
    }
    byId("data-file-full").textContent = state.dataFile;
  }
  function toggle(a, on) {
    if (on) { a.removeAttribute("aria-disabled"); a.classList.remove("off"); a.tabIndex = 0; }
    else { a.setAttribute("aria-disabled", "true"); a.classList.add("off"); a.tabIndex = -1; }
  }
  ["preview", "download"].forEach(function (id) {
    byId(id).addEventListener("click", function (ev) { if (byId(id).classList.contains("off")) { ev.preventDefault(); flash("Not yet: see the checks above.", "bad"); } });
  });

  byId("clear").addEventListener("click", function () {
    if (!state.products.length) { flash("The product list is already empty."); return; }
    if (!window.confirm("Remove all " + state.products.length + " products? Their links will say “no longer listed” in the next storefront you build.")) return;
    api("POST", "api/clear").then(function (s) { state = s; draw(); flash("Product list cleared.", "ok"); }).catch(fail);
  });

  /* ---------- draw ---------- */
  function drawLastImport() {
    var box = byId("last-import"); clear(box);
    var i = state.import;
    if (!i.file) return;
    box.appendChild(el("p", "hint", "Current list: " + state.products.length + " products from " + i.file + ", imported " + when(i.at) + "."));
    if (i.warnings.length) {
      var d = el("details", "assumptions");
      d.appendChild(el("summary", "", i.warnings.length + " warning(s) from that import"));
      d.appendChild(problemList(i.warnings, "warn-list"));
      box.appendChild(d);
    }
  }

  function draw() {
    byId("data-file").textContent = state.dataFile;
    drawLastImport(); drawProducts(); fillSettings(); drawPhone(); drawRules(); drawStore();
  }

  api("GET", "api/state").then(function (s) { state = s; draw(); }).catch(fail);
})();
