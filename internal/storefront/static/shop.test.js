// Run by `go test ./internal/storefront` (TestShopJS) and by `node --test` directly.
const test = require("node:test");
const assert = require("node:assert/strict");
const s = require("./shop.js");

const products = {
  "TOTE-1": { title: "Blue tote", unit: 125000, stock: "in_stock" },
  "DIYA-6": { title: "Clay diya set", unit: 8550, stock: "unknown" },
  "SHAWL": { title: "Kullu shawl", unit: 349900, stock: "preorder" },
  "MAT": { title: "Sabai mat", unit: 45000, stock: "out_of_stock" },
};
const shop = { store: "Asha Prints", currency: "INR", country: "IN", asOf: "29 Dec 2026", phone: "919876543210" };

test("formatMinor matches the Go formatting", () => {
  assert.equal(s.formatMinor(12500000, "INR"), "₹1,25,000.00");
  assert.equal(s.formatMinor(1234567800, "INR"), "₹1,23,45,678.00");
  assert.equal(s.formatMinor(12500000, "PHP"), "₱125,000.00");
  assert.equal(s.formatMinor(5, "PHP"), "₱0.05");
  assert.throws(() => s.formatMinor(12.5, "INR"));
});

test("hand calculation: 2 × ₹1,250.00 + 3 × ₹85.50 = ₹2,756.50", () => {
  const saved = JSON.stringify([{ id: "TOTE-1", qty: 2 }, { id: "DIYA-6", qty: 3 }]);
  const cart = s.readCart(saved, products);
  assert.equal(cart.lines.length, 2);
  assert.equal(s.total(cart.lines), 275650);
  assert.equal(s.formatMinor(s.total(cart.lines), "INR"), "₹2,756.50");
});

test("a cart that outlived the catalogue drops gone and out-of-stock items, with reasons", () => {
  const saved = JSON.stringify([{ id: "TOTE-1", qty: 1 }, { id: "OLD", qty: 1 }, { id: "MAT", qty: 2 }, { id: "SHAWL", qty: 1.5 }]);
  const cart = s.readCart(saved, products);
  assert.deepEqual(cart.lines.map((l) => l.id), ["TOTE-1"]);
  assert.equal(cart.dropped.length, 3);
  assert.match(cart.dropped.join(" "), /no longer in the catalogue/);
  assert.match(cart.dropped.join(" "), /Sabai mat is now out of stock/);
  assert.equal(s.readCart("{not json", products).dropped.length, 1);
});

test("quantities are whole numbers from 1 to 999", () => {
  for (const bad of ["0", "-1", "1.5", "1e3", "", "abc", "1000"]) assert.equal(s.parseQty(bad), null, bad);
  assert.equal(s.parseQty(" 12 "), 12);
  const merged = s.addToCart(s.addToCart("[]", "TOTE-1", 2), "TOTE-1", 998);
  assert.deepEqual(JSON.parse(merged), [{ id: "TOTE-1", qty: 999 }]);
});

test("the message is a request with the date, never a confirmation", () => {
  const cart = s.readCart(JSON.stringify([{ id: "TOTE-1", qty: 2 }, { id: "DIYA-6", qty: 3 }, { id: "SHAWL", qty: 1 }]), products);
  const msg = s.buildMessage(shop, cart.lines, { name: "Ravi", address: "Pickup", note: "" }, "ORD-20261229-AB12");
  assert.match(msg, /^Order request for Asha Prints\nRef ORD-20261229-AB12/);
  assert.match(msg, /2 × ₹1,250.00 = ₹2,500.00/);
  assert.match(msg, /3 × ₹85.50 = ₹256.50 \(stock to be confirmed\)/);
  assert.match(msg, /made to order/);
  assert.match(msg, /Items total: ₹6,255.50/);
  assert.match(msg, /as listed in your online catalogue on 29 Dec 2026/);
  assert.doesNotMatch(msg, /order (is )?confirmed|\bpaid\b|has been sent/i);
});

test("the wa.me link survives & + # % and newlines and decodes back exactly", () => {
  const text = "Order #14\n2 × Mango & Lime + 20% off (it's) ₹ 😊 पाव";
  const link = s.chatLink("919876543210", text);
  const q = link.split("?text=")[1];
  assert.doesNotMatch(q, /[ +&#\n'()!*]/);
  assert.equal(decodeURIComponent(q), text);
  assert.equal(new URL(link).searchParams.get("text"), text);
  assert.throws(() => s.chatLink("", text));
  assert.throws(() => s.chatLink("0919876543210", text));
});

test("GSTIN: shape and check character", () => {
  assert.equal(s.gstinCheck("27AAPFU0939F1ZV").ok, true);
  assert.equal(s.gstinCheck(" 27aapfu0939f1zv ").ok, true);
  assert.equal(s.gstinCheck("27AAPFU0939F1ZW").ok, false); // one character off
  assert.equal(s.gstinCheck("27AAPFU0939F1Z").ok, false);
  assert.equal(s.gstinCheck("").ok, false);
});

test("PH TIN: 9 digits with an optional 3- or 5-digit branch code", () => {
  assert.deepEqual(s.tinCheck("123 456 789 000"), { ok: true, value: "123-456-789-000", why: "" });
  assert.equal(s.tinCheck("123456789").ok, true);
  assert.equal(s.tinCheck("12345678900000").ok, true);
  assert.equal(s.tinCheck("1234567890").ok, false);
  assert.equal(s.tinCheck("12345678").ok, false);
});

test("the buyer form is refused until it is complete, and invoice fields are checked", () => {
  const lines = s.readCart(JSON.stringify([{ id: "TOTE-1", qty: 1 }]), products).lines;
  const blank = { name: " ", address: "", note: "", wantInvoice: false, taxId: "", taxName: "", taxAddress: "" };
  assert.equal(s.checkBuyer(shop, [], blank).why.length, 3);
  const ok = { ...blank, name: "Ravi", address: "Pickup" };
  assert.equal(s.checkBuyer(shop, lines, ok).why.length, 0);
  const inv = { ...ok, wantInvoice: true, taxId: "27AAPFU0939F1ZW", taxName: "Ravi Traders", taxAddress: "Pune" };
  assert.match(s.checkBuyer(shop, lines, inv).why.join(" "), /GSTIN/);
  const ph = s.checkBuyer({ ...shop, country: "PH" }, lines, { ...inv, taxId: "123456789000" });
  assert.equal(ph.why.length, 0);
  assert.equal(ph.buyer.invoice.id, "123-456-789-000");
  const msg = s.buildMessage({ ...shop, country: "PH", currency: "PHP" }, lines, ph.buyer, "R");
  assert.match(msg, /TIN: 123-456-789-000/);
});

test("the order reference has the date and four characters", () => {
  assert.equal(s.makeRef(new Date(2026, 11, 29), [0, 35, 36, 71]), "ORD-20261229-0Z0Z");
});
