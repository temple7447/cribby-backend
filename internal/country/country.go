// Package country is Cribby's list of African countries: each one's currency, money symbol and
// phone code. Cribby started in Nigeria, so NG is the default for anything stored before
// countries existed. The website, dashboard and app keep a copy of this table (countries.ts);
// change both together.
package country

import (
	"strconv"
	"strings"
	"unicode"
)

type Country struct {
	Code     string `json:"code"`     // ISO 3166-1 alpha-2, e.g. NG
	Name     string `json:"name"`     // English short name
	Currency string `json:"currency"` // ISO 4217, e.g. NGN
	Symbol   string `json:"symbol"`   // how prices are written, e.g. ₦
	Dial     string `json:"dial"`     // phone country code without +, e.g. 234
}

// Default is where Cribby started; rows saved before countries existed are Nigerian.
const Default = "NG"

// All African countries, alphabetical by name.
var All = []Country{
	{"DZ", "Algeria", "DZD", "DA", "213"},
	{"AO", "Angola", "AOA", "Kz", "244"},
	{"BJ", "Benin", "XOF", "CFA", "229"},
	{"BW", "Botswana", "BWP", "P", "267"},
	{"BF", "Burkina Faso", "XOF", "CFA", "226"},
	{"BI", "Burundi", "BIF", "FBu", "257"},
	{"CV", "Cabo Verde", "CVE", "Esc", "238"},
	{"CM", "Cameroon", "XAF", "FCFA", "237"},
	{"CF", "Central African Republic", "XAF", "FCFA", "236"},
	{"TD", "Chad", "XAF", "FCFA", "235"},
	{"KM", "Comoros", "KMF", "CF", "269"},
	{"CG", "Congo", "XAF", "FCFA", "242"},
	{"CI", "Côte d'Ivoire", "XOF", "CFA", "225"},
	{"CD", "DR Congo", "CDF", "FC", "243"},
	{"DJ", "Djibouti", "DJF", "Fdj", "253"},
	{"EG", "Egypt", "EGP", "E£", "20"},
	{"GQ", "Equatorial Guinea", "XAF", "FCFA", "240"},
	{"ER", "Eritrea", "ERN", "Nfk", "291"},
	{"SZ", "Eswatini", "SZL", "E", "268"},
	{"ET", "Ethiopia", "ETB", "Br", "251"},
	{"GA", "Gabon", "XAF", "FCFA", "241"},
	{"GM", "Gambia", "GMD", "D", "220"},
	{"GH", "Ghana", "GHS", "GH₵", "233"},
	{"GN", "Guinea", "GNF", "FG", "224"},
	{"GW", "Guinea-Bissau", "XOF", "CFA", "245"},
	{"KE", "Kenya", "KES", "KSh", "254"},
	{"LS", "Lesotho", "LSL", "L", "266"},
	{"LR", "Liberia", "LRD", "L$", "231"},
	{"LY", "Libya", "LYD", "LD", "218"},
	{"MG", "Madagascar", "MGA", "Ar", "261"},
	{"MW", "Malawi", "MWK", "MK", "265"},
	{"ML", "Mali", "XOF", "CFA", "223"},
	{"MR", "Mauritania", "MRU", "UM", "222"},
	{"MU", "Mauritius", "MUR", "Rs", "230"},
	{"MA", "Morocco", "MAD", "DH", "212"},
	{"MZ", "Mozambique", "MZN", "MT", "258"},
	{"NA", "Namibia", "NAD", "N$", "264"},
	{"NE", "Niger", "XOF", "CFA", "227"},
	{"NG", "Nigeria", "NGN", "₦", "234"},
	{"RW", "Rwanda", "RWF", "FRw", "250"},
	{"ST", "São Tomé and Príncipe", "STN", "Db", "239"},
	{"SN", "Senegal", "XOF", "CFA", "221"},
	{"SC", "Seychelles", "SCR", "SR", "248"},
	{"SL", "Sierra Leone", "SLE", "Le", "232"},
	{"SO", "Somalia", "SOS", "Sh", "252"},
	{"ZA", "South Africa", "ZAR", "R", "27"},
	{"SS", "South Sudan", "SSP", "SSP", "211"},
	{"SD", "Sudan", "SDG", "SDG", "249"},
	{"TZ", "Tanzania", "TZS", "TSh", "255"},
	{"TG", "Togo", "XOF", "CFA", "228"},
	{"TN", "Tunisia", "TND", "DT", "216"},
	{"UG", "Uganda", "UGX", "USh", "256"},
	{"ZM", "Zambia", "ZMW", "K", "260"},
	{"ZW", "Zimbabwe", "USD", "US$", "263"},
}

var byCode = func() map[string]Country {
	m := map[string]Country{}
	for _, c := range All {
		m[c.Code] = c
	}
	return m
}()

// Get returns the country for a code (any case); unknown or empty codes give Nigeria.
func Get(code string) Country {
	if c, ok := byCode[strings.ToUpper(strings.TrimSpace(code))]; ok {
		return c
	}
	return byCode[Default]
}

// Valid reports whether code is one of Cribby's countries.
func Valid(code string) bool {
	_, ok := byCode[strings.ToUpper(strings.TrimSpace(code))]
	return ok
}

// Normalize returns the upper-case code, or Default when it is not a known country.
func Normalize(code string) string { return Get(code).Code }

// Money writes an amount the way people in that country read prices: ₦45,000 · GH₵450 · KSh 12,000 · R3,500.
func Money(code string, amount int) string {
	c := Get(code)
	sym := c.Symbol
	sep := ""
	if r := []rune(sym); len(r) >= 2 && unicode.IsLetter(r[len(r)-1]) {
		sep = " " // KSh 12,000, CFA 5,000; but GH₵450, E£90
	}
	sign := ""
	if amount < 0 {
		sign, amount = "-", -amount
	}
	return sign + sym + sep + group(amount)
}

func group(n int) string {
	s := strconv.Itoa(n)
	var b strings.Builder
	for i, ch := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	return b.String()
}

// MoneyIn writes an amount in a currency (ISO 4217): used for payments, which store their currency.
func MoneyIn(currency string, amount int) string {
	cur := strings.ToUpper(strings.TrimSpace(currency))
	for _, c := range All {
		if c.Currency == cur {
			return Money(c.Code, amount)
		}
	}
	return Money(Default, amount)
}
