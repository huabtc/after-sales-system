package tracking

import "testing"

func withCheck(s string) string {
	for d := '0'; d <= '9'; d++ {
		if checkDigit(s + string(d)) {
			return s + string(d)
		}
	}
	panic("no check digit")
}

func TestRead(t *testing.T) {
	usps := withCheck("940011189922385798201")
	for _, c := range []struct{ raw, number, carrier string }{
		{"1Z999AA10123456784", "1Z999AA10123456784", "UPS"},
		{"1z 999 aa1 01 2345 6784", "1Z999AA10123456784", "UPS"},
		{usps, usps, "USPS"},
		{"\x1d420" + "94107" + "\x1d" + usps, usps, "USPS"},
		{"420" + "941071234" + usps, usps, "USPS"},
		{"420" + "941079999" + usps, usps, "USPS"}, // ZIP+4 that itself looks like a number
		{"9622001900000000000000776632517510"[:34], "776632517510", "FedEx"},
		{"9612019000000123456789"[:22], "000000123456789", "FedEx"},
		{"SF1234567890123", "SF1234567890123", "SF"},
		{"78912345678901", "78912345678901", ""},
		{"42094107", "", ""}, // the ZIP code barcode
		{"420941071234", "", ""},
		{"EX-000123", "", ""}, // our own label
		{"https://example.com/123456789012", "", ""},
		{"SN-5", "", ""},
		{"", "", ""},
	} {
		got := Read(c.raw)
		if c.number == "" {
			if got != nil {
				t.Errorf("%q = %v, want nothing", c.raw, got)
			}
			continue
		}
		if len(got) == 0 || got[0] != (Code{c.number, c.carrier}) {
			t.Errorf("%q = %v, want %s %s", c.raw, got, c.carrier, c.number)
		}
	}
	all := ReadAll([]string{"42094107", "123456789012", "1Z999AA10123456784"})
	if len(all) != 2 || all[0].Carrier != "UPS" {
		t.Errorf("a UPS label reads as %v", all)
	}
	if Clean(" my number ") != "my number" {
		t.Error("an unknown number must stay as typed")
	}
}
