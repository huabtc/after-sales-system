// Package core holds what every module shares: who is calling, and errors the
// client can act on.
package core

import (
	"context"
	"fmt"
	"slices"
)

// Error is a problem the caller can fix. Clients translate Code; the server
// never sends user-facing prose.
type Error struct {
	Status int    `json:"-"`
	Code   string `json:"code"`
	Field  string `json:"field,omitempty"`
}

func (e *Error) Error() string { return fmt.Sprintf("%s %s", e.Code, e.Field) }

func Invalid(code, field string) *Error { return &Error{422, code, field} }
func Conflict(code string) *Error       { return &Error{409, code, ""} }

var (
	Unauthorized = &Error{401, "unauthorized", ""}
	Forbidden    = &Error{403, "forbidden", ""}
	NotFound     = &Error{404, "not_found", ""}
	Stale        = &Error{409, "stale", ""}
)

// Grant is one role held at one organization, reaching everything below it.
type Grant struct {
	OrgID       *int64   `json:"org_id"`
	Role        string   `json:"role"`
	Permissions []string `json:"permissions"`
}

type Actor struct {
	UserID       int64   `json:"id"`
	Login        string  `json:"login"`
	Name         string  `json:"name"`
	MakerID      *int64  `json:"maker_id"`
	MustChange   bool    `json:"must_change_password"`
	TwoStep      bool    `json:"two_step"`
	NeedsTwoStep bool    `json:"needs_two_step"` // must link an authenticator app before anything else
	Grants       []Grant `json:"grants"`
}

// Can reports whether the actor holds the permission anywhere, fully or for
// their own orders. Which rows it covers is decided by row-level security.
func (a *Actor) Can(permission string) bool {
	return slices.ContainsFunc(a.Grants, func(g Grant) bool {
		return slices.Contains(g.Permissions, permission) || slices.Contains(g.Permissions, permission+":own")
	})
}

// Roots lists the organizations where the actor holds the permission in full,
// and those where it covers only their own orders.
func (a *Actor) Roots(permission string) (full, own []int64) {
	full, own = []int64{}, []int64{}
	for _, g := range a.Grants {
		if g.OrgID == nil {
			continue
		}
		if slices.Contains(g.Permissions, permission) {
			full = append(full, *g.OrgID)
		}
		if slices.Contains(g.Permissions, permission+":own") {
			own = append(own, *g.OrgID)
		}
	}
	return
}

type actorKey struct{}

func WithActor(ctx context.Context, a *Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

func ActorFrom(ctx context.Context) *Actor {
	a, _ := ctx.Value(actorKey{}).(*Actor)
	return a
}

// Covers reports whether the actor holds the permission in full at the unit
// with this path, or at any unit above it.
func (a *Actor) Covers(path []int64, permission string) bool {
	full, _ := a.Roots(permission)
	return slices.ContainsFunc(full, func(id int64) bool { return slices.Contains(path, id) })
}

var currencies = map[string]string{"US": "USD", "CN": "CNY", "JP": "JPY", "IT": "EUR"}

// Currency is the currency used in a country.
func Currency(country string) (string, bool) {
	c, ok := currencies[country]
	return c, ok
}
