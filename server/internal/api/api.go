// Package api connects the modules to HTTP routes.
package api

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"aftersales/internal/auth"
	"aftersales/internal/catalog"
	"aftersales/internal/core"
	"aftersales/internal/db"
	"aftersales/internal/orders"
	"aftersales/internal/org"
	"aftersales/internal/parcels"
	"aftersales/internal/photos"
	"aftersales/internal/returns"
	"aftersales/internal/sheet"
	"aftersales/internal/stock"
	"aftersales/internal/users"
)

type Config struct {
	DB             *db.DB
	Store          photos.Store
	SecureCookie   bool
	Key            []byte // encrypts two-step secrets
	RequireTwoStep bool
	Web            fs.FS // the built admin site, or nil
}

func New(c Config) http.Handler {
	signIn := &auth.Service{DB: c.DB, SecureCookie: c.SecureCookie, Key: c.Key, RequireTwoStep: c.RequireTwoStep}
	orgs, people, cat := &org.Service{DB: c.DB}, &users.Service{DB: c.DB}, &catalog.Service{DB: c.DB}
	ord, ret, pic := &orders.Service{DB: c.DB}, &returns.Service{DB: c.DB}, &photos.Service{DB: c.DB, Store: c.Store}

	parts, box := &stock.Service{DB: c.DB}, &parcels.Service{DB: c.DB}

	in := http.NewServeMux() // everything here needs a session
	for route, h := range map[string]func(*http.Request) (any, error){
		"GET /api/me":                                signIn.Me,
		"POST /api/me/password":                      signIn.ChangePassword,
		"POST /api/me/two-step":                      signIn.StartTwoStep,
		"POST /api/me/two-step/confirm":              signIn.ConfirmTwoStep,
		"POST /api/users/{id}/two-step/reset":        people.ResetTwoStep,
		"GET /api/orgs":                              orgs.List,
		"POST /api/orgs":                             orgs.Create,
		"PUT /api/orgs/{id}":                         orgs.Update,
		"POST /api/orgs/{id}/move":                   orgs.Move,
		"GET /api/roles":                             people.Roles,
		"GET /api/users":                             people.List,
		"POST /api/users":                            people.Create,
		"PUT /api/users/{id}":                        people.Update,
		"POST /api/users/{id}/password":              people.ResetPassword,
		"GET /api/catalog":                           cat.Get,
		"POST /api/makers":                           cat.SaveMaker,
		"PUT /api/makers/{id}":                       cat.SaveMaker,
		"POST /api/products":                         cat.SaveProduct,
		"PUT /api/products/{id}":                     cat.SaveProduct,
		"POST /api/fault-codes":                      cat.SaveFaultCode,
		"PUT /api/fault-codes/{id}":                  cat.SaveFaultCode,
		"GET /api/summary":                           ord.Summary,
		"GET /api/devices":                           ord.Lookup,
		"GET /api/orders":                            ord.List,
		"POST /api/orders":                           ord.Create,
		"GET /api/orders/{id}":                       ord.Get,
		"POST /api/orders/{id}/actions":              ord.Act,
		"PUT /api/orders/{id}/quote":                 ord.SetQuote,
		"GET /api/orders/{id}/technicians":           ord.Technicians,
		"PUT /api/orders/{id}/technician":            ord.Assign,
		"PUT /api/orders/{id}/record":                ord.SaveRecord,
		"POST /api/orders/{id}/photos":               pic.Upload,
		"GET /api/orders/{id}/available":             ord.Available,
		"POST /api/orders/{id}/parts":                ord.UsePart,
		"GET /api/parts":                             parts.Parts,
		"POST /api/parts":                            parts.SavePart,
		"PUT /api/parts/{id}":                        parts.SavePart,
		"GET /api/stock":                             parts.List,
		"GET /api/stock/places":                      parts.Places,
		"GET /api/stock/moves":                       parts.Moves,
		"PUT /api/stock/minimum":                     parts.SetMinimum,
		"POST /api/stock/receive":                    parts.Receive,
		"POST /api/stock/issue":                      parts.Issue,
		"GET /api/stock/counts":                      parts.Counts,
		"POST /api/stock/counts":                     parts.CreateCount,
		"POST /api/stock/counts/{id}/review":         parts.ReviewCount,
		"POST /api/imports/parts":                    stock.ImportParts(c.DB),
		"POST /api/imports/stock":                    stock.ImportOpening(c.DB),
		"POST /api/imports/devices":                  orders.ImportDevices(c.DB),
		"GET /api/cases":                             ord.Cases,
		"POST /api/cases/{id}/review":                ord.ReviewCase,
		"GET /api/returns":                           ret.List,
		"POST /api/returns":                          ret.Create,
		"GET /api/returns/centers":                   ret.Centers,
		"POST /api/returns/{id}/actions":             ret.Act,
		"GET /api/parcels":                           box.List,
		"POST /api/parcels/{id}/link":                box.Link,
		"POST /api/parcels/{id}/check":               box.Check,
		"POST /api/parcels/{id}/resolve":             box.Resolve,
		"POST /api/parcels/{id}/void":                box.Void,
		"POST /api/parcels/{id}/reprint":             box.Reprint,
		"POST /api/parcels/{id}/claims":              box.Claim,
		"POST /api/parcels/{id}/claims/{claim}":      box.Decide,
		"POST /api/parcels/{id}/photos":              pic.UploadParcel,
		"GET /api/stations":                          box.Stations,
		"POST /api/stations":                         box.AddStation,
		"PUT /api/stations/{id}":                     box.SetStation,
		"POST /api/orders/{id}/old-parts":            ord.AddOld,
		"POST /api/orders/{id}/old-parts/{old}/void": ord.VoidOld,
		"GET /api/old-parts":                         parts.OldParts,
		"POST /api/old-parts/{id}/actions":           parts.DecideOld,
		"GET /api/scraps":                            parts.Scraps,
		"POST /api/scraps":                           parts.CreateScrap,
		"POST /api/scraps/{id}/review":               parts.ReviewScrap,
		"POST /api/scraps/{id}/dispose":              parts.Dispose,
		"POST /api/scraps/{id}/photos":               pic.UploadScrap,
	} {
		in.HandleFunc(route, core.JSON(h))
	}
	in.HandleFunc("GET /api/photos/{id}", pic.Serve)
	in.HandleFunc("GET /api/scrap-photos/{id}", pic.ServeScrap)
	in.HandleFunc("GET /api/imports/parts/template", sheet.Template("parts", stock.PartColumns))
	in.HandleFunc("GET /api/imports/stock/template", sheet.Template("stock", stock.StockColumns))
	in.HandleFunc("GET /api/imports/devices/template", sheet.Template("devices", orders.DeviceColumns))

	in.HandleFunc("GET /api/parcel-photos/{id}", pic.ServeParcel)

	station := http.NewServeMux() // for scanning stations, which hold a token of their own
	station.HandleFunc("GET /api/station", core.JSON(box.Station))
	station.HandleFunc("POST /api/station/scan", core.JSON(box.Scan))
	station.HandleFunc("POST /api/station/parcels/{id}/printed", core.JSON(box.Printed))
	station.HandleFunc("POST /api/station/parcels/{id}/check", core.JSON(box.Check))
	station.HandleFunc("POST /api/station/parcels/{id}/photos", core.JSON(pic.UploadParcel))

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", signIn.Login)
	mux.HandleFunc("POST /api/logout", signIn.Logout)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		if err := c.DB.Pool.Ping(r.Context()); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	})
	mux.Handle("/api/", signIn.Require(in))
	mux.Handle("/api/station", box.Require(station))
	mux.Handle("/api/station/", box.Require(station))
	if c.Web != nil {
		mux.Handle("/", site(c.Web))
	}
	return headers(http.NewCrossOriginProtection().Handler(mux))
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

// site serves the built files, and index.html for the addresses of its pages.
func site(files fs.FS) http.Handler {
	server := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if _, err := fs.Stat(files, name); name != "" && err == nil && strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			server.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, files, "index.html")
	})
}
