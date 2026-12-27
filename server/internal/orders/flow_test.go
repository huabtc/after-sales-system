package orders

import (
	"errors"
	"testing"
	"time"

	"aftersales/internal/core"
)

func TestWarrantyEnd(t *testing.T) {
	for _, c := range []struct {
		bought string
		months int
		want   string
	}{
		{"2026-01-15", 12, "2027-01-15"},
		{"2026-08-31", 6, "2027-02-28"},
		{"2024-02-29", 12, "2025-02-28"},
		{"2026-12-31", 0, "2026-12-31"},
	} {
		d, _ := time.Parse(time.DateOnly, c.bought)
		if got := warrantyEnd(d, c.months).Format(time.DateOnly); got != c.want {
			t.Errorf("%s + %d months = %s, want %s", c.bought, c.months, got, c.want)
		}
	}
}

func TestSteps(t *testing.T) {
	tech, amount := int64(1), int64(100)
	for _, c := range []struct {
		name, action string
		o            Order
		want, code   string
	}{
		{"paid work needs a quote", "advance", Order{Status: "received", Mode: "mail", Cover: "paid", TechnicianID: &tech}, "quote", ""},
		{"warranty skips the quote", "advance", Order{Status: "received", Mode: "mail", Cover: "warranty", TechnicianID: &tech}, "repair", ""},
		{"accepted quote is not asked again", "advance", Order{Status: "assigned", Mode: "onsite", Cover: "paid", TechnicianID: &tech, QuoteAccepted: true}, "repair", ""},
		{"no technician", "advance", Order{Status: "received", Mode: "mail", Cover: "warranty"}, "", "needs_technician"},
		{"no amount", "advance", Order{Status: "quote", Cover: "paid"}, "", "needs_quote"},
		{"accepted", "advance", Order{Status: "quote", Cover: "paid", QuoteAmount: &amount}, "repair", ""},
		{"onsite closes after inspection", "advance", Order{Status: "qc", Mode: "onsite"}, "done", ""},
		{"mail is sent back after inspection", "advance", Order{Status: "qc", Mode: "mail"}, "ready", ""},
		{"declined mail is sent back", "decline", Order{Status: "quote", Mode: "mail"}, "ready", ""},
		{"declined onsite ends", "decline", Order{Status: "quote", Mode: "onsite"}, "cancelled", ""},
		{"cannot cancel what we already hold", "cancel", Order{Status: "received"}, "", "not_allowed_now"},
		{"closed", "advance", Order{Status: "done"}, "", "order_closed"},
	} {
		st, err := resolve(&c.o, c.action, "reason")
		var e *core.Error
		errors.As(err, &e)
		if st.to != c.want || (e != nil) != (c.code != "") || (e != nil && e.Code != c.code) {
			t.Errorf("%s: got %q, %v", c.name, st.to, err)
		}
	}
	if _, err := resolve(&Order{Status: "qc"}, "fail_qc", " "); err == nil {
		t.Error("failing inspection must need a reason")
	}
}
