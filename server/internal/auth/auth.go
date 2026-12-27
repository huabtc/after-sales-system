// Package auth signs people in and out and loads what they may do.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/argon2"

	"aftersales/internal/core"
	"aftersales/internal/db"
)

const (
	cookieName  = "session"
	sessionLife = 12 * time.Hour
	appLife     = 30 * 24 * time.Hour // a phone in the field, behind its own lock
	maxFailures = 8
	lockTime    = 15 * time.Minute
	minPassword = 10

	argonTime, argonMemory, argonThreads = 2, 19 * 1024, 1
)

type Service struct {
	DB             *db.DB
	SecureCookie   bool
	Key            []byte // 32 bytes, encrypts two-step secrets
	RequireTwoStep bool   // for staff; makers may choose
}

func HashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, 32)
	e := base64.RawStdEncoding
	return fmt.Sprintf("argon2id$%d$%d$%d$%s$%s", argonTime, argonMemory, argonThreads, e.EncodeToString(salt), e.EncodeToString(key))
}

func checkPassword(hash, pw string) bool {
	var t, m uint32
	var p uint8
	parts := strings.Split(hash, "$")
	if len(parts) != 6 {
		return false
	}
	if _, err := fmt.Sscanf(strings.Join(parts[1:4], " "), "%d %d %d", &t, &m, &p); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	key, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil {
		return false
	}
	return subtle.ConstantTimeCompare(key, argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(key)))) == 1
}

func ValidPassword(pw string) error {
	if utf8.RuneCountInString(pw) < minPassword || len(pw) > 256 {
		return core.Invalid("weak_password", "password")
	}
	return nil
}

// Compared when the login does not exist, so response time does not reveal it.
var decoyHash = HashPassword(rand.Text())

var (
	badLogin     = &core.Error{Status: 401, Code: "bad_login"}
	badCode      = &core.Error{Status: 401, Code: "bad_code"}
	codeRequired = &core.Error{Status: 401, Code: "code_required"}
)

type loginInput struct {
	Login    string `json:"login"`
	Password string `json:"password"`
	Code     string `json:"code"`
	App      bool   `json:"app"` // an installed app: answers with a token instead of a cookie
}

func (s *Service) Login(w http.ResponseWriter, r *http.Request) {
	in, err := core.Body[loginInput](r)
	if err != nil {
		core.WriteError(w, r, err)
		return
	}
	token, err := s.login(r.Context(), in)
	if err != nil {
		core.WriteError(w, r, err)
		return
	}
	if in.App {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"token": token})
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, Secure: s.SecureCookie, SameSite: http.SameSiteLaxMode, MaxAge: int(sessionLife.Seconds())})
	w.WriteHeader(http.StatusNoContent)
}

type account struct {
	id     int64
	login  string
	hash   string
	secret []byte // sealed; nil without two-step sign-in
	usable bool
}

func (s *Service) account(ctx context.Context, login string) (*account, error) {
	a := &account{}
	err := s.DB.Pool.QueryRow(ctx, `select u.id, u.login, u.password_hash, u.totp_secret,
		u.active and (u.locked_until is null or u.locked_until < now()) and coalesce(m.active, true)
		from users u left join makers m on m.id = u.maker_id where u.login = lower(btrim($1))`, login).Scan(&a.id, &a.login, &a.hash, &a.secret, &a.usable)
	return a, err
}

// verify checks the password and, where two-step sign-in is on, the code. Both
// count towards the same lock, which only a complete sign-in clears.
func (s *Service) verify(ctx context.Context, a *account, password, code string) error {
	ok := checkPassword(a.hash, password)
	if !a.usable {
		return badLogin
	}
	if !ok {
		return s.failed(ctx, a, badLogin)
	}
	if a.secret == nil {
		return nil
	}
	if strings.TrimSpace(code) == "" {
		return codeRequired
	}
	ok, err := s.useCode(ctx, a, code)
	if err != nil {
		return err
	}
	if !ok {
		return s.failed(ctx, a, badCode)
	}
	return nil
}

func (s *Service) failed(ctx context.Context, a *account, answer error) error {
	_, err := s.DB.Pool.Exec(ctx, `update users set
		locked_until = case when failed_logins + 1 >= $2 then now() + $3::interval else locked_until end,
		failed_logins = case when failed_logins + 1 >= $2 then 0 else failed_logins + 1 end
		where id = $1`, a.id, maxFailures, lockTime)
	if err != nil {
		return err
	}
	return answer
}

func (s *Service) login(ctx context.Context, in loginInput) (string, error) {
	a, err := s.account(ctx, in.Login)
	if errors.Is(err, pgx.ErrNoRows) {
		checkPassword(decoyHash, in.Password)
		return "", badLogin
	}
	if err != nil {
		return "", err
	}
	if err := s.verify(ctx, a, in.Password, in.Code); err != nil {
		return "", err
	}
	life := sessionLife
	if in.App {
		life = appLife
	}
	token := rand.Text()
	sum := sha256.Sum256([]byte(token))
	return token, pgx.BeginFunc(ctx, s.DB.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `update users set failed_logins = 0, locked_until = null where id = $1`, a.id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from sessions where expires_at < now()`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into sessions (token_hash, user_id, expires_at) values ($1, $2, now() + $3::interval)`, sum[:], a.id, life)
		return err
	})
}

func tokenHash(r *http.Request) []byte {
	token := ""
	if c, err := r.Cookie(cookieName); err == nil {
		token = c.Value
	} else if t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		token = t
	}
	if token == "" {
		return nil
	}
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (s *Service) Logout(w http.ResponseWriter, r *http.Request) {
	if h := tokenHash(r); h != nil {
		if _, err := s.DB.Pool.Exec(r.Context(), `delete from sessions where token_hash = $1`, h); err != nil {
			core.WriteError(w, r, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", HttpOnly: true, Secure: s.SecureCookie, MaxAge: -1})
	w.WriteHeader(http.StatusNoContent)
}

// Require loads the actor from the session. Roles are read on every request, so
// a removed role or a disabled account takes effect at once.
func (s *Service) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, err := s.actor(r.Context(), tokenHash(r))
		if err != nil {
			core.WriteError(w, r, err)
			return
		}
		if a.MustChange && r.URL.Path != "/api/me" && r.URL.Path != "/api/me/password" {
			core.WriteError(w, r, &core.Error{Status: 403, Code: "password_change_required"})
			return
		}
		if a.NeedsTwoStep && !strings.HasPrefix(r.URL.Path, "/api/me") {
			core.WriteError(w, r, &core.Error{Status: 403, Code: "two_step_required"})
			return
		}
		next.ServeHTTP(w, r.WithContext(core.WithActor(r.Context(), a)))
	})
}

func (s *Service) actor(ctx context.Context, hash []byte) (*core.Actor, error) {
	if hash == nil {
		return nil, core.Unauthorized
	}
	a := &core.Actor{Grants: []core.Grant{}}
	err := s.DB.Pool.QueryRow(ctx, `select u.id, u.login, u.name, u.maker_id, u.must_change_password, u.totp_secret is not null
		from sessions s join users u on u.id = s.user_id left join makers m on m.id = u.maker_id
		where s.token_hash = $1 and s.expires_at > now() and u.active and coalesce(m.active, true)`, hash).
		Scan(&a.UserID, &a.Login, &a.Name, &a.MakerID, &a.MustChange, &a.TwoStep)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, core.Unauthorized
	}
	if err != nil {
		return nil, err
	}
	a.NeedsTwoStep = s.RequireTwoStep && a.MakerID == nil && !a.TwoStep
	rows, err := s.DB.Pool.Query(ctx, `select ur.org_id, r.code, array_agg(p.permission order by p.permission)
		from user_roles ur join roles r on r.id = ur.role_id join role_permissions p on p.role_id = r.id
		where ur.user_id = $1 group by ur.org_id, r.code order by 2, 1`, a.UserID)
	if err != nil {
		return nil, err
	}
	a.Grants, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (g core.Grant, err error) {
		err = row.Scan(&g.OrgID, &g.Role, &g.Permissions)
		return
	})
	return a, err
}

func (s *Service) Me(r *http.Request) (any, error) { return core.ActorFrom(r.Context()), nil }

func (s *Service) ChangePassword(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err := ValidPassword(in.New); err != nil {
		return nil, err
	}
	a := core.ActorFrom(r.Context())
	var hash string
	if err := s.DB.Pool.QueryRow(r.Context(), `select password_hash from users where id = $1`, a.UserID).Scan(&hash); err != nil {
		return nil, err
	}
	if !checkPassword(hash, in.Current) {
		return nil, core.Invalid("wrong_password", "current")
	}
	if in.Current == in.New {
		return nil, core.Invalid("same_password", "new")
	}
	return nil, pgx.BeginFunc(r.Context(), s.DB.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `update users set password_hash = $2, must_change_password = false where id = $1`, a.UserID, HashPassword(in.New)); err != nil {
			return err
		}
		// Sign out everywhere else.
		if _, err := tx.Exec(r.Context(), `delete from sessions where user_id = $1 and token_hash <> $2`, a.UserID, tokenHash(r)); err != nil {
			return err
		}
		return db.Audit(r.Context(), tx, a, "password.change", fmt.Sprintf("user:%d", a.UserID), nil, nil)
	})
}
