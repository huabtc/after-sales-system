// Package tracking recognizes the tracking number in what a barcode holds.
package tracking

import (
	"regexp"
	"slices"
	"strings"
)

// Code is one reading of a barcode.
type Code struct {
	Number  string
	Carrier string // empty when the format is not one we know
}

var notAlnum = regexp.MustCompile(`[^A-Z0-9]+`)

// Key is the form numbers are compared in. The database function track_key does the same.
func Key(s string) string { return notAlnum.ReplaceAllString(strings.ToUpper(s), "") }

var carriers = []struct {
	name string
	re   *regexp.Regexp
}{
	{"UPS", regexp.MustCompile(`^1Z[A-Z0-9]{16}$`)},
	{"USPS", regexp.MustCompile(`^9[1-5](\d{18}|\d{20}|\d{24})$`)},
	{"USPS", regexp.MustCompile(`^[A-Z]{2}\d{9}US$`)},
	{"FedEx", regexp.MustCompile(`^96\d{20}$`)},
	{"SF", regexp.MustCompile(`^SF\d{12,15}$`)},
	{"JD", regexp.MustCompile(`^JD[A-Z0-9]{11,18}$`)},
	{"YTO", regexp.MustCompile(`^YT\d{13,16}$`)},
	{"J&T", regexp.MustCompile(`^JT\d{13}$`)},
	{"EMS", regexp.MustCompile(`^[A-Z]{2}\d{9}CN$`)},
	{"Post", regexp.MustCompile(`^[A-Z]{2}\d{9}[A-Z]{2}$`)},
}

var (
	plausible = regexp.MustCompile(`^[A-Z]{0,4}\d{9,24}[A-Z]{0,2}$`)
	routing   = regexp.MustCompile(`^420(\d{5}|\d{9})$`) // the ZIP code barcode on UPS and USPS labels
	usps      = regexp.MustCompile(`^420\d{25,35}$`)
	fedex34   = regexp.MustCompile(`^\d{34}$`)
)

// Read returns the tracking numbers a barcode may stand for, the likeliest
// first, or nothing when it cannot be one.
func Read(raw string) []Code {
	s := Key(raw)
	if usps.MatchString(s) {
		var good []Code
		// 420, a ZIP code of 5 or 9 digits, then the number with its check digit.
		for _, n := range []int{8, 12} {
			if c := one(s[n:]); c.Carrier == "USPS" && checkDigit(c.Number) {
				good = append(good, c)
			}
		}
		if good != nil {
			return good
		}
	}
	if fedex34.MatchString(s) {
		return []Code{{s[22:], "FedEx"}}
	}
	if routing.MatchString(s) || !plausible.MatchString(s) && one(s).Carrier == "" {
		return nil
	}
	c := []Code{one(s)}
	if c[0].Carrier == "FedEx" { // a Ground barcode; people know the last 15 digits
		c = []Code{{s[7:], "FedEx"}, c[0]}
	}
	return c
}

func one(s string) Code {
	for _, c := range carriers {
		if c.re.MatchString(s) {
			return Code{s, c.name}
		}
	}
	return Code{Number: s}
}

// checkDigit is the usual modulo 10 check with weights 3 and 1 from the right.
func checkDigit(s string) bool {
	sum := 0
	for i := range len(s) {
		d := int(s[len(s)-1-i] - '0')
		if i%2 == 1 {
			d *= 3
		}
		sum += d
	}
	return sum%10 == 0
}

// ReadAll reads every barcode seen at once, known carriers first. A shipping
// label carries several barcodes and only one is the tracking number.
func ReadAll(raw []string) []Code {
	var out []Code
	for _, r := range raw {
		for _, c := range Read(r) {
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Code) int {
		rank := func(c Code) int {
			if c.Carrier == "" {
				return 1
			}
			return 0
		}
		return rank(a) - rank(b)
	})
	return out
}

// Clean tidies a number that a person typed or scanned into a form.
func Clean(s string) string {
	if c := Read(s); len(c) > 0 && c[0].Carrier != "" {
		return c[0].Number
	}
	return strings.TrimSpace(s)
}
