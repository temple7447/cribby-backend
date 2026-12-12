package country

import "testing"

func TestMoneyAndLookup(t *testing.T) {
	cases := map[string]string{
		Money("NG", 45000):  "₦45,000",
		Money("gh", 450):    "GH₵450",
		Money("KE", 12000):  "KSh 12,000",
		Money("ZA", 3500):   "R3,500",
		Money("", 1000000):  "₦1,000,000",
		Money("XX", 5):      "₦5",
		Money("SN", 250000): "CFA 250,000",
		Money("NG", -2000):  "-₦2,000",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
	if len(All) != 54 {
		t.Fatalf("want 54 African countries, got %d", len(All))
	}
	if !Valid("ke") || Valid("US") || Normalize("zz") != "NG" || Get("GH").Currency != "GHS" {
		t.Fatal("lookup")
	}
}
