// Command server runs the after-sales system.
//
//	server [-config config.json]         apply migrations and serve
//	server [-config config.json] init    create the first organization and administrator
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/api"
	"aftersales/internal/auth"
	"aftersales/internal/db"
	"aftersales/internal/photos"
)

// config holds every setting, secrets included. The real file stays out of the
// repository; config.example.json shows its shape.
type config struct {
	DatabaseURL  string `json:"database_url"`
	Addr         string `json:"addr"`
	FileDir      string `json:"file_dir"`      // photo originals
	WebDir       string `json:"web_dir"`       // the built admin site; empty to serve the API only
	CookieSecure bool   `json:"cookie_secure"` // false only for local use without HTTPS
}

func load(path string) (c config, err error) {
	c = config{Addr: ":8080", FileDir: "data/files", CookieSecure: true}
	f, err := os.Open(path)
	if err != nil {
		return c, fmt.Errorf("%w (copy config.example.json to config.json and fill it in)", err)
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("%s: database_url is empty", path)
	}
	return c, nil
}

func main() {
	if err := run(); err != nil {
		slog.Error("stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	path := flag.String("config", "config.json", "settings file")
	flag.Parse()
	conf, err := load(*path)
	if err != nil {
		return err
	}
	d, err := db.Open(ctx, conf.DatabaseURL)
	if err != nil {
		return err
	}
	defer d.Pool.Close()
	if err := d.Migrate(ctx); err != nil {
		return err
	}
	if args := flag.Args(); len(args) > 0 {
		if args[0] != "init" {
			return fmt.Errorf("unknown command %q", args[0])
		}
		return initialize(ctx, d, args[1:])
	}
	var web fs.FS
	if conf.WebDir != "" {
		web = os.DirFS(conf.WebDir)
	}
	srv := &http.Server{
		Addr: conf.Addr,
		Handler: api.New(api.Config{DB: d, Store: photos.Dir(conf.FileDir),
			SecureCookie: conf.CookieSecure, Web: web}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute, // photos over slow connections
		IdleTimeout:       2 * time.Minute,
	}
	go func() {
		<-ctx.Done()
		wait, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		srv.Shutdown(wait)
	}()
	slog.Info("listening", "addr", srv.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// initialize sets up an empty system and prints the administrator's password once.
func initialize(ctx context.Context, d *db.DB, args []string) error {
	f := flag.NewFlagSet("init", flag.ContinueOnError)
	orgName := f.String("org", "总部", "name of the top organization")
	login := f.String("login", "admin", "administrator login")
	name := f.String("name", "管理员", "administrator name")
	if err := f.Parse(args); err != nil {
		return err
	}
	password := rand.Text()[:16]
	err := pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		var used bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from users) or exists (select 1 from org_units)`).Scan(&used); err != nil {
			return err
		}
		if used {
			return errors.New("the system is already set up")
		}
		_, err := tx.Exec(ctx, `with o as (insert into org_units (kind, name) values ('hq', $1) returning id),
			u as (insert into users (login, name, password_hash) values (lower(btrim($2)), $3, $4) returning id)
			select 1 from o, u`, *orgName, *login, *name, auth.HashPassword(password))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update org_units set path = array[id]`); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into user_roles (user_id, role_id, org_id) select u.id, r.id, o.id from users u, roles r, org_units o where r.code = 'hq_admin'`)
		return err
	})
	if err != nil {
		return err
	}
	fmt.Printf("login:    %s\npassword: %s\nChange the password at first sign-in.\n", *login, password)
	return nil
}
