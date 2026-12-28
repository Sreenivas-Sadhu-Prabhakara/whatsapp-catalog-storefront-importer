package catalog

// Every rule text the storefront prints lives in this one file, with its source
// and the date it was read. None of it is applied by the tool as law: the order
// form only collects the buyer's details, and the seller's own invoice is what
// has to comply. Each text tells the reader to check current rules.

// Rule is one sourced statement shown to buyers or sellers.
type Rule struct {
	Text    string `json:"text"`
	Source  string `json:"source"`
	Checked string `json:"checked"`
}

// InvoiceRule is shown beside the optional invoice fields at checkout.
func InvoiceRule(c Country) Rule {
	if c == Philippines {
		return Rule{
			Text:    "Under BIR Revenue Regulations No. 7-2024 (as amended by RR 11-2024), a VAT-registered buyer can claim the input VAT on an invoice only if, among other things, the buyer's registered name and TIN are properly shown on it. Fill these only if you need them on your invoice. This form is not an invoice; the seller issues one. Check current rules.",
			Source:  "https://www.grantthornton.com.ph/insights/articles-and-updates1/tax-notes/clarification-on-the-invoicing-requirements-per-rr-no-7-2024-as-amended-by-rr-no-11-2024/",
			Checked: "29 December 2026",
		}
	}
	return Rule{
		Text:    "Under rule 46(d) of the CGST Rules, 2017, a tax invoice shows the name, address and GSTIN of a registered recipient. Fill these only if you need a GST invoice for input tax credit. This form is not an invoice; the seller issues one. Check current rules.",
		Source:  "https://cbic-gst.gov.in/gst-invoice-rules.html",
		Checked: "29 December 2026",
	}
}

// CommercePolicyRule reminds the seller that what may be sold through a WhatsApp
// catalogue is set by WhatsApp's Commerce Policy, which this tool does not check.
var CommercePolicyRule = Rule{
	Text:    "WhatsApp's Commerce Policy lists goods that may not be sold through its commerce features (for example alcohol, tobacco, drugs, weapons, animals, adult products). This tool does not check your products against it.",
	Source:  "https://business.whatsapp.com/policy",
	Checked: "29 December 2026",
}

// ClickToChatRule is the link format the order button uses.
var ClickToChatRule = Rule{
	Text:    "Click-to-chat links are https://wa.me/<number>?text=<url-encoded text>, the number in full international format with no plus, zeroes, brackets or dashes.",
	Source:  "https://faq.whatsapp.com/5913398998672934",
	Checked: "29 December 2026",
}
