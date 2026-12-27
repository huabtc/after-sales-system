package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/core"
	"aftersales/internal/db"
)

const recoveryCodes = 10

func recoveryHash(code string) []byte {
	code = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
	sum := sha256.Sum256([]byte(code))
	return sum[:]
}

// useCode accepts a code from the authenticator app or a recovery code, each only once.
func (s *Service) useCode(ctx context.Context, a *account, code string) (bool, error) {
	code = strings.TrimSpace(code)
	if len(code) == 6 {
		secret, err := s.unseal(a.id, a.secret)
		if err != nil {
			return false, err
		}
		step := stepOf(secret, code, time.Now())
		if step == 0 {
			return false, nil
		}
		tag, err := s.DB.Pool.Exec(ctx, `update users set totp_step = $2 where id = $1 and totp_step < $2`, a.id, step)
		return tag.RowsAffected() == 1, err
	}
	var used bool
	err := pgx.BeginFunc(ctx, s.DB.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `delete from recovery_codes where user_id = $1 and code_hash = $2`, a.id, recoveryHash(code))
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		used = true
		return db.Audit(ctx, tx, &core.Actor{UserID: a.id}, "two_step.recovery_code", fmt.Sprintf("user:%d", a.id), nil, nil)
	})
	return used, err
}

// StartTwoStep makes a new secret to scan. The one in use, if any, stays valid
// until the new one is confirmed.
func (s *Service) StartTwoStep(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}](r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	a, err := s.account(ctx, core.ActorFrom(ctx).Login)
	if err != nil {
		return nil, err
	}
	// Not 401, which would tell the client that the session has ended.
	switch err := s.verify(ctx, a, in.Password, in.Code); {
	case errors.Is(err, badLogin):
		return nil, core.Invalid("wrong_password", "password")
	case errors.Is(err, badCode), errors.Is(err, codeRequired):
		return nil, core.Invalid("bad_code", "code")
	case err != nil:
		return nil, err
	}
	secret := newSecret()
	box, err := s.seal(a.id, secret)
	if err != nil {
		return nil, err
	}
	if _, err := s.DB.Pool.Exec(ctx, `update users set totp_pending = $2 where id = $1`, a.id, box); err != nil {
		return nil, err
	}
	return map[string]string{"key": base32Key.EncodeToString(secret), "uri": keyURI(a.login, secret)}, nil
}

// ConfirmTwoStep turns the new secret on once the user has shown that their app
// produces its codes, and returns recovery codes that are shown only once.
func (s *Service) ConfirmTwoStep(r *http.Request) (any, error) {
	in, err := core.Body[struct {
		Code string `json:"code"`
	}](r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	a := core.ActorFrom(ctx)
	var box []byte
	if err := s.DB.Pool.QueryRow(ctx, `select totp_pending from users where id = $1`, a.UserID).Scan(&box); err != nil {
		return nil, err
	}
	if box == nil {
		return nil, core.Stale
	}
	secret, err := s.unseal(a.UserID, box)
	if err != nil {
		return nil, err
	}
	step := stepOf(secret, strings.TrimSpace(in.Code), time.Now())
	if step == 0 {
		return nil, core.Invalid("bad_code", "code")
	}
	codes := make([]string, recoveryCodes)
	err = pgx.BeginFunc(ctx, s.DB.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update users set totp_secret = totp_pending, totp_pending = null, totp_step = $3
			where id = $1 and totp_pending = $2`, a.UserID, box, step)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return core.Stale
		}
		if _, err := tx.Exec(ctx, `delete from recovery_codes where user_id = $1`, a.UserID); err != nil {
			return err
		}
		for i := range codes {
			c := rand.Text()[:10]
			codes[i] = c[:5] + "-" + c[5:]
			if _, err := tx.Exec(ctx, `insert into recovery_codes (user_id, code_hash) values ($1, $2)`, a.UserID, recoveryHash(c)); err != nil {
				return err
			}
		}
		// Sign out everywhere else.
		if _, err := tx.Exec(ctx, `delete from sessions where user_id = $1 and token_hash <> $2`, a.UserID, tokenHash(r)); err != nil {
			return err
		}
		return db.Audit(ctx, tx, a, "two_step.on", fmt.Sprintf("user:%d", a.UserID), nil, nil)
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"recovery_codes": codes}, nil
}

// ClearTwoStep removes the linked app, for somebody who lost both the phone and
// the recovery codes, and signs the account out.
func ClearTwoStep(ctx context.Context, tx pgx.Tx, user int64) error {
	for _, sql := range []string{
		`update users set totp_secret = null, totp_pending = null where id = $1`,
		`delete from recovery_codes where user_id = $1`,
		`delete from sessions where user_id = $1`,
	} {
		if _, err := tx.Exec(ctx, sql, user); err != nil {
			return err
		}
	}
	return nil
}
