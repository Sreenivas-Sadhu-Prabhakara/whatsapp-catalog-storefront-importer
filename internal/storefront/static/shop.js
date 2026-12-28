/* Storefront script: the order list, the totals and the WhatsApp message.
 *
 * It sends nothing. It writes a message and a wa.me link; the buyer opens the
 * link, reads the message in their own WhatsApp, and presses send — or does not.
 * Money is whole minor units (paise / centavos) in safe integers, never floats.
 * Everything a buyer typed goes into the page as text, never as markup. */
(function () {
  "use strict";

  /* ---------- pure functions (tested with node --test) ---------- */

  function group(digits, indian) {
    if (digits.length <= 3) return digits;
    var head = digits.slice(0, -3), tail = digits.slice(-3), step = indian ? 2 : 3, parts = [];
    while (head.length > step) { parts.unshift(head.slice(-step)); head = head.slice(0, -step); }
    parts.unshift(head);
    return parts.join(",") + "," + tail;
  }

  // Same output as the Go side: ₹1,25,000.00 or ₱125,000.00.
  function formatMinor(minor, currency) {
    if (!Number.isSafeInteger(minor)) throw new Error("amount is not a whole number of minor units");
    var sign = minor < 0 ? "-" : "";
    minor = Math.abs(minor);
    var whole = String(Math.floor(minor / 100)), cents = String(minor % 100);
    if (cents.length < 2) cents = "0" + cents;
    var sym = currency === "INR" ? "₹" : currency === "PHP" ? "₱" : currency + " ";
    return sign + sym + group(whole, currency === "INR") + "." + cents;
  }

  // RFC 3986: everything outside A-Z a-z 0-9 - _ . ~ becomes %XX. encodeURIComponent
  // already does that except for ! ' ( ) *, which are escaped here too.
  function strictEncode(text) {
    return encodeURIComponent(text).replace(/[!'()*]/g, function (c) {
      return "%" + c.charCodeAt(0).toString(16).toUpperCase();
    });
  }

  function chatLink(digits, text) {
    if (!/^[1-9][0-9]{7,14}$/.test(digits)) throw new Error("the shop's WhatsApp number is not set correctly");
    return "https://wa.me/" + digits + "?text=" + strictEncode(text);
  }

  var B36 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ";

  // GSTIN: 2-digit state code, 10-character PAN, entity number, "Z", check character.
  // This checks the shape and the check character only; it cannot tell whether the
  // GSTIN is registered or belongs to the buyer.
  function gstinCheck(raw) {
    var s = String(raw || "").toUpperCase().replace(/[\s-]/g, "");
    if (!/^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$/.test(s)) {
      return { ok: false, value: s, why: "a GSTIN is 15 characters: 2 digits, 5 letters, 4 digits, a letter, a digit or letter, Z, and a check character" };
    }
    var sum = 0;
    for (var i = 0; i < 14; i++) {
      var p = B36.indexOf(s[i]) * (i % 2 === 0 ? 1 : 2);
      sum += Math.floor(p / 36) + (p % 36);
    }
    var want = B36[(36 - (sum % 36)) % 36];
    if (s[14] !== want) return { ok: false, value: s, why: "the last character of this GSTIN does not match its check character: one character is probably mistyped" };
    return { ok: true, value: s, why: "" };
  }

  // Philippine TIN: 9 digits, optionally followed by a 3- or 5-digit branch code.
  // Shape only: BIR publishes no check-digit rule this tool could apply.
  function tinCheck(raw) {
    var s = String(raw || "").replace(/[\s-]/g, "");
    if (!/^[0-9]{9}([0-9]{3}|[0-9]{5})?$/.test(s)) {
      return { ok: false, value: s, why: "a TIN is 9 digits, optionally followed by a 3- or 5-digit branch code (e.g. 123-456-789-000)" };
    }
    var shown = s.slice(0, 3) + "-" + s.slice(3, 6) + "-" + s.slice(6, 9) + (s.length > 9 ? "-" + s.slice(9) : "");
    return { ok: true, value: shown, why: "" };
  }

  var MAX_QTY = 999;

  function parseQty(raw) {
    var s = String(raw).trim();
    if (!/^[0-9]+$/.test(s)) return null;
    var n = Number(s);
    return n >= 1 && n <= MAX_QTY ? n : null;
  }

  // Reads the saved order list against today's catalogue. A saved item that has
  // gone, or gone out of stock since it was added, is dropped with its reason —
  // never kept at a price or a stock flag that is no longer true.
  function readCart(saved, products) {
    var out = { lines: [], dropped: [] }, list = [];
    try { list = JSON.parse(saved || "[]"); } catch (e) { out.dropped.push("the saved order list could not be read and was cleared"); return out; }
    if (!Array.isArray(list)) list = [];
    list.forEach(function (item) {
      var p = item && products[item.id];
      if (!p) { out.dropped.push("an item you added (" + String(item && item.id) + ") is no longer in the catalogue"); return; }
      if (p.stock === "out_of_stock") { out.dropped.push(p.title + " is now out of stock"); return; }
      var q = parseQty(item.qty);
      if (q === null) { out.dropped.push(p.title + ": the saved quantity was not a whole number from 1 to " + MAX_QTY); return; }
      if (!Number.isSafeInteger(p.unit) || p.unit <= 0) { out.dropped.push(p.title + ": its price could not be read"); return; }
      out.lines.push({ id: item.id, qty: q, title: p.title, unit: p.unit, stock: p.stock, line: q * p.unit });
    });
    return out;
  }

  function addToCart(saved, id, qty) {
    var list = [];
    try { list = JSON.parse(saved || "[]"); } catch (e) { list = []; }
    if (!Array.isArray(list)) list = [];
    var hit = list.filter(function (i) { return i && i.id === id; })[0];
    if (hit) hit.qty = Math.min(MAX_QTY, (parseQty(hit.qty) || 0) + qty);
    else list.push({ id: id, qty: qty });
    return JSON.stringify(list);
  }

  function total(lines) {
    var sum = 0;
    lines.forEach(function (l) { sum += l.line; });
    if (!Number.isSafeInteger(sum)) throw new Error("the order total is too large to add up exactly");
    return sum;
  }

  var NOTE = {
    unknown: "stock to be confirmed",
    preorder: "made to order: please tell me when it can be ready",
  };

  // The message a buyer reads and sends. It is a request: it never says
  // "confirmed" or "paid", and it carries the date the prices were listed.
  function buildMessage(shop, lines, buyer, ref) {
    var m = ["Order request for " + shop.store, "Ref " + ref, ""];
    lines.forEach(function (l, i) {
      m.push((i + 1) + ". " + l.title + " [" + l.id + "]");
      m.push("   " + l.qty + " × " + formatMinor(l.unit, shop.currency) + " = " + formatMinor(l.line, shop.currency) +
        (NOTE[l.stock] ? " (" + NOTE[l.stock] + ")" : ""));
    });
    m.push("Items total: " + formatMinor(total(lines), shop.currency));
    m.push("Delivery and any other charges are not included.");
    m.push("");
    m.push("Name: " + buyer.name);
    m.push("Deliver to / pickup: " + buyer.address);
    if (buyer.note) m.push("Note: " + buyer.note);
    if (buyer.invoice) {
      m.push("");
      m.push("For my invoice:");
      if (shop.country === "PH") m.push("TIN: " + buyer.invoice.id);
      else m.push("GSTIN: " + buyer.invoice.id);
      m.push("Registered name: " + buyer.invoice.name);
      m.push("Billing address: " + buyer.invoice.address);
    }
    m.push("");
    m.push("Prices and stock as listed in your online catalogue on " + shop.asOf + ". Please confirm availability and the final amount.");
    return m.join("\n");
  }

  // Validates the buyer's form. Returns the problems, in the order of the form.
  function checkBuyer(shop, lines, form) {
    var why = [], buyer = { name: form.name.trim(), address: form.address.trim(), note: form.note.trim(), invoice: null };
    if (!lines.length) why.push("Your order list is empty: add something from a product page.");
    if (!buyer.name) why.push("Enter your name.");
    if (!buyer.address) why.push("Enter where to deliver, or that you will pick up.");
    if (form.wantInvoice) {
      var c = shop.country === "PH" ? tinCheck(form.taxId) : gstinCheck(form.taxId);
      if (!c.ok) why.push((shop.country === "PH" ? "TIN: " : "GSTIN: ") + c.why + ".");
      if (!form.taxName.trim()) why.push("Enter the registered name for the invoice.");
      if (!form.taxAddress.trim()) why.push("Enter the billing address for the invoice.");
      buyer.invoice = { id: c.value, name: form.taxName.trim(), address: form.taxAddress.trim() };
    }
    return { why: why, buyer: buyer };
  }

  function makeRef(date, randomValues) {
    var d = date.getFullYear() * 10000 + (date.getMonth() + 1) * 100 + date.getDate(), s = "";
    for (var i = 0; i < 4; i++) s += B36[randomValues[i] % 36];
    return "ORD-" + d + "-" + s;
  }

  var api = { formatMinor: formatMinor, strictEncode: strictEncode, chatLink: chatLink, gstinCheck: gstinCheck,
    tinCheck: tinCheck, parseQty: parseQty, readCart: readCart, addToCart: addToCart, total: total,
    buildMessage: buildMessage, checkBuyer: checkBuyer, makeRef: makeRef };
  if (typeof module !== "undefined" && module.exports) { module.exports = api; return; }

  /* ---------- the page ---------- */

  var shop = window.SHOP;
  if (!shop) return;
  var KEY = "cart:" + shop.key;

  function store() {
    try { var t = "__t"; localStorage.setItem(t, t); localStorage.removeItem(t); return localStorage; } catch (e) { return null; }
  }
  var ls = store();
  function saved() { return ls ? ls.getItem(KEY) : "[]"; }
  function save(v) { if (ls) ls.setItem(KEY, v); }

  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined) n.textContent = text;
    return n;
  }

  function count() {
    var c = readCart(saved(), shop.products), n = 0;
    c.lines.forEach(function (l) { n += l.qty; });
    document.querySelectorAll("[data-count]").forEach(function (s) { s.textContent = n ? "(" + n + ")" : ""; });
  }

  // product page
  var buy = document.querySelector("form.buy");
  if (buy) {
    buy.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var msg = buy.querySelector(".msg"), q = parseQty(buy.querySelector("input[name=qty]").value);
      if (!ls) { msg.textContent = "This browser is not keeping an order list (private mode?). Use “Ask about this on WhatsApp” instead."; return; }
      if (q === null) { msg.textContent = "Quantity must be a whole number from 1 to " + MAX_QTY + "."; return; }
      save(addToCart(saved(), buy.getAttribute("data-id"), q));
      count();
      msg.textContent = "Added to your order. ";
      var a = el("a", "", "View your order");
      a.href = buy.getAttribute("data-order");
      msg.appendChild(a);
    });
  }

  // order page
  var root = document.getElementById("order");
  if (root) drawOrder(root);

  function drawOrder(root) {
    var cart = readCart(saved(), shop.products);
    save(JSON.stringify(cart.lines.map(function (l) { return { id: l.id, qty: l.qty }; })));
    var list = document.getElementById("lines"), dropped = document.getElementById("dropped");
    list.textContent = ""; dropped.textContent = "";
    cart.dropped.forEach(function (d) { dropped.appendChild(el("li", "", d)); });
    dropped.hidden = !cart.dropped.length;
    if (!cart.lines.length) list.appendChild(el("p", "empty", "Your order list is empty. Open a product and choose “Add to order”."));
    cart.lines.forEach(function (l) {
      var row = el("div", "line");
      var name = el("div", "lname", l.title);
      if (NOTE[l.stock]) name.appendChild(el("span", "lnote", " · " + NOTE[l.stock]));
      row.appendChild(name);
      row.appendChild(el("div", "lmath", l.qty + " × " + formatMinor(l.unit, shop.currency) + " = " + formatMinor(l.line, shop.currency)));
      var rm = el("button", "rm", "Remove");
      rm.type = "button";
      rm.setAttribute("aria-label", "Remove " + l.title);
      rm.addEventListener("click", function () {
        save(JSON.stringify(cart.lines.filter(function (x) { return x.id !== l.id; }).map(function (x) { return { id: x.id, qty: x.qty }; })));
        count(); drawOrder(root);
      });
      row.appendChild(rm);
      list.appendChild(row);
    });
    document.getElementById("total").textContent = formatMinor(total(cart.lines), shop.currency);
    count();
    return cart;
  }

  var form = document.getElementById("buyer");
  if (form) {
    var want = document.getElementById("want-invoice"), inv = document.getElementById("invoice-fields");
    if (want && inv) want.addEventListener("change", function () { inv.hidden = !want.checked; });
    form.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var cart = drawOrder(root), out = document.getElementById("result"), errs = document.getElementById("errors");
      var v = function (id) { var n = document.getElementById(id); return n ? n.value : ""; };
      var res = checkBuyer(shop, cart.lines, { name: v("b-name"), address: v("b-addr"), note: v("b-note"),
        wantInvoice: !!(want && want.checked), taxId: v("t-id"), taxName: v("t-name"), taxAddress: v("t-addr") });
      errs.textContent = "";
      res.why.forEach(function (w) { errs.appendChild(el("li", "", w)); });
      errs.hidden = !res.why.length;
      out.hidden = true;
      if (res.why.length) { errs.focus(); return; }
      var rnd = new Uint32Array(4);
      (window.crypto || {}).getRandomValues ? window.crypto.getRandomValues(rnd) : rnd.forEach(function (_, i) { rnd[i] = Math.floor(Math.random() * 36); });
      var text = buildMessage(shop, cart.lines, res.buyer, makeRef(new Date(), rnd));
      document.getElementById("message").textContent = text;
      document.getElementById("send").href = chatLink(shop.phone, text);
      out.hidden = false;
      out.scrollIntoView({ block: "start" });
    });
  }

  count();
})();
