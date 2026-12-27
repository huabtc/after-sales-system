package orders

import (
	"strings"
	"time"

	"aftersales/internal/core"
)

// step is one move of an order: where it goes and who may make it.
type step struct {
	to         string
	permission string
}

// next returns the regular next step, or an error naming what is missing.
// New orders move on when a technician is assigned, so they have no step here.
func next(o *Order) (step, error) {
	startRepair := func() (step, error) {
		if o.TechnicianID == nil {
			return step{}, core.Conflict("needs_technician")
		}
		if o.Cover == "paid" && !o.QuoteAccepted {
			return step{"quote", "order.repair"}, nil
		}
		return step{"repair", "order.repair"}, nil
	}
	switch o.Status {
	case "new":
		return step{}, core.Conflict("needs_technician")
	case "transit":
		return step{"received", "order.receive"}, nil
	case "assigned", "received":
		return startRepair()
	case "quote":
		if o.QuoteAmount == nil {
			return step{}, core.Conflict("needs_quote")
		}
		return step{"repair", "order.quote"}, nil
	case "repair":
		return step{"qc", "order.repair"}, nil
	case "qc":
		if o.Mode == "mail" {
			return step{"ready", "order.qc"}, nil
		}
		return step{"done", "order.qc"}, nil
	case "ready":
		return step{"shipped", "order.ship"}, nil
	case "shipped":
		return step{"done", "order.ship"}, nil
	}
	return step{}, core.Conflict("order_closed")
}

// resolve turns a requested action into a step.
func resolve(o *Order, action, note string) (step, error) {
	needNote := func(s step) (step, error) {
		if strings.TrimSpace(note) == "" {
			return step{}, core.Invalid("required", "note")
		}
		return s, nil
	}
	switch action {
	case "advance":
		return next(o)
	case "decline": // the customer refused the quote
		if o.Status != "quote" {
			break
		}
		if o.Mode == "mail" {
			return step{"ready", "order.quote"}, nil // send the product back unrepaired
		}
		return step{"cancelled", "order.quote"}, nil
	case "fail_qc":
		if o.Status != "qc" {
			break
		}
		return needNote(step{"repair", "order.qc"})
	case "cancel":
		switch o.Status {
		case "new", "assigned", "transit": // nothing received and nothing repaired yet
			return needNote(step{"cancelled", "order.create"})
		}
	}
	return step{}, core.Conflict("not_allowed_now")
}

// warrantyEnd is the last day of warranty. A purchase on the 31st ends on the
// last day of a shorter month.
func warrantyEnd(purchase time.Time, months int) time.Time {
	y, m, d := purchase.Date()
	first := time.Date(y, m+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return time.Date(first.Year(), first.Month(), min(d, last), 0, 0, 0, 0, time.UTC)
}

var currencies = map[string]string{"US": "USD", "CN": "CNY", "JP": "JPY", "IT": "EUR"}
