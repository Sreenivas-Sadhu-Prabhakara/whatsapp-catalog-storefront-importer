# WhatsApp Catalog to Storefront Importer

Part of **Open MSME**: free, open-source tools for micro and small businesses in India and the Philippines.
Hub: https://sreenivas-sadhu-prabhakara.github.io/openmsme/

## What it does

It reads a WhatsApp Business / Meta catalogue file and builds a small static storefront that the seller hosts:

- **Import with checks.** It reads CSV or TSV in Meta's catalogue feed layout: `id`, `title` and `price` are required, and
  `description`, `availability`, `sale_price`, `image_link`, `brand`, and `inventory` / `quantity_to_sell_on_facebook`
  are used when present. Prices become integer paise or centavos. A file with **any** bad row imports nothing; every
  problem is listed by line. Two IDs that would make the same link (`TOTE-1` and `tote_1`) are refused. Titles that differ
  only in case, spacing or punctuation are flagged as possibly listed twice.
- **Stock flags.** Each product is *In stock*, *Out of stock*, *Made to order* or *Stock to be confirmed* (the file said
  nothing). The seller can set their own flag; the next import replaces it with the file's and names each one replaced.
  A quantity at or under a threshold (default 3) shows *Few left*. Out-of-stock products have no order button.
- **Shareable product links.** One page per product at `p/<slug-of-id>.html`, with canonical address, Open Graph tags for
  the link preview in chats, a sitemap and robots.txt. A product dropped from a later file keeps its page, which says
  it is no longer listed; its link is never reused for a different product.
- **Order capture that routes to WhatsApp.** `order.html` keeps the buyer's list in their own browser, adds it up in
  whole minor units, and writes a message with the lines, the total, the buyer's name and delivery, optional invoice
  details (GSTIN in India, TIN in the Philippines), and the date the prices were listed. The buyer opens the `wa.me`
  link and sends the message themselves. Every product page also has an "Ask about this on WhatsApp" link that works
  without JavaScript.
- **Preview and download.** A preview inside the tool, and a `.zip` of the storefront folder for any static host.

## Who it's for

WhatsApp-first craft sellers in India and the Philippines who want a web address and search-visible pages for their
catalogue while still taking orders in WhatsApp. Related Open MSME tools: the
[WhatsApp catalogue order book](https://sreenivas-sadhu-prabhakara.github.io/whatsapp-catalog-order-book/) keeps
orders on your machine, and the
[multi-marketplace listing exporter](https://sreenivas-sadhu-prabhakara.github.io/multi-marketplace-listing-exporter/)
writes marketplace upload files.

## The named rules it implements

| Rule | What the tool does | Source (read 29 Dec 2026) |
|---|---|---|
| Meta catalogue fields: `price` is "number space ISO-code" with a period decimal, e.g. `9.99 USD`; one currency per feed; `availability` is `in stock` / `out of stock` / `preorder`; `inventory` is another name for `quantity_to_sell_on_facebook` | Parses this layout. It also accepts `₹1,250`, `Rs. 450` and `PHP 450`, and Meta's older `available for order` / `discontinued`. Any other currency, or two quantity fields that disagree, is refused | https://developers.facebook.com/docs/commerce-platform/catalog/fields/ |
| WhatsApp click to chat: `https://wa.me/<number>?text=<urlencodedtext>`, full international number, "omit any zeroes, brackets, or dashes" | Normalises the seller's number (+91 / +63, trunk 0 dropped, also when typed after the country code; a wrong length is refused, and an Indian number must have 10 digits after +91; a +63 number of unusual length, such as a landline, gets a warning) and encodes the text to RFC 3986 unreserved characters (a space is `%20`, never `+`) | https://faq.whatsapp.com/5913398998672934 |
| CGST Rules 2017, rule 46(d): a tax invoice shows "name, address and GSTIN or UIN, if registered, of the recipient" | Optional GSTIN, registered-name and billing-address fields at checkout. The GSTIN is checked for shape and check character only | https://cbic-gst.gov.in/gst-invoice-rules.html |
| BIR RR No. 7-2024 as amended by RR 11-2024: a VAT-registered buyer can claim input VAT if, among other things, the buyer's registered name and TIN are properly shown on the invoice | Optional TIN, registered-name and billing-address fields. The TIN is checked for shape only (9 digits, plus an optional 3- or 5-digit branch code) | https://www.grantthornton.com.ph/insights/articles-and-updates1/tax-notes/clarification-on-the-invoicing-requirements-per-rr-no-7-2024-as-amended-by-rr-no-11-2024/ |
| WhatsApp Business Commerce Policy (prohibited goods for commerce features) | **Not checked.** The interface says so | https://business.whatsapp.com/policy |

Rule texts shown to users live in one file, `internal/catalog/rules.go`.

Not printed, because I could not open a primary or professional page that states it: a ₱1,000 threshold for
showing the buyer's name, address and TIN under RR 7-2024 appeared only in search snippets. Check current rules.

`law_check` for this entry names RMC 123-2026, which moves the date for a new withholding-tax line on invoices. This tool
issues no invoice, so that date does not affect it.

## Install and run

Go 1.25 or later, standard library only.

```sh
go build -o whatsapp-catalog-storefront-importer .
./whatsapp-catalog-storefront-importer                         # http://127.0.0.1:8080/
./whatsapp-catalog-storefront-importer -addr 127.0.0.1:8369 -data ~/shop.json
go test ./...            # also runs the storefront script's tests with node, if node is installed
```

1. **Import**: choose your catalogue file. The WhatsApp Business app has no export button that I could find. If your
   catalogue is in Meta Commerce Manager, use the data-feed file you upload there. Otherwise, download the empty
   template and fill it in.
2. **Store settings**: set the store name, country (this fixes the currency), WhatsApp number and the web address you
   will host at. Tap the test link on your phone: it should open your own chat.
3. **Build the storefront**: open the preview, then download the `.zip` and upload the folder inside it to GitHub Pages,
   Cloudflare Pages, Netlify Drop or your own hosting. If `image_link` uses paths such as `images/tote.jpg`, add those
   files to an `images/` folder first.

## Data and privacy

One JSON file (`-data`, default `./whatsapp-catalog-storefront-importer-data.json`), written with mode 0600 and replaced
atomically. An empty or unreadable file is refused at start-up rather than opened as an empty shop. Who can read it:
your own user account, anyone with administrator access to this machine, and anyone with access to your backups. It
holds your phone number and catalogue. The tool binds to loopback, refuses changes sent by other websites open in the same browser, and makes no outbound network call. The preview
does not load remote photos for that reason. The downloaded file name carries only the date.

The published storefront holds no buyer data. A buyer's order list stays in their own browser (localStorage) until
they send the message.

## Scope and accuracy: what it does NOT do

- It does not fetch the catalogue from WhatsApp or Meta, and does not sync with them. When stock or prices change,
  import again, download again and upload again. The pages say "as of" the date they were built from.
- It does not host anything, send any message, or record orders. A buyer's message is a request; the tool never
  calls an order confirmed, paid or sent.
- It does not take payments, and it computes no tax, discount or delivery charge. The total is the listed prices times
  the quantities.
- Sale prices with a `sale_price_effective_date` are not used: a static page cannot end a sale on time, so the full
  price is shown, with a warning at import.
- Photo links on Facebook/WhatsApp servers (`fbcdn.net`, `whatsapp.net`) are flagged: they are often signed and
  time-limited. Use your own photos in `images/`.
- Variants (`item_group_id`) are listed as separate products, not grouped.
- A GSTIN that passes the check character can still be unregistered or belong to someone else. A TIN gets a shape
  check only.

MIT licence.
