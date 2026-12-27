// Package photos stores repair pictures. Originals are kept unchanged in file
// storage; the database links each one to its order, maker and repair step.
package photos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"aftersales/internal/core"
	"aftersales/internal/db"
)

const (
	maxBytes  = 15 << 20
	maxPixels = 100_000_000
)

// Store keeps files by key. Put must be safe to repeat with the same content.
type Store interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
}

// Dir stores files in a local folder.
type Dir string

func (d Dir) Put(_ context.Context, key string, data []byte) error {
	path := filepath.Join(string(d), key)
	if _, err := os.Stat(path); err == nil {
		return nil // keys are content hashes, so it is the same file
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (d Dir) Get(_ context.Context, key string) ([]byte, error) {
	return os.ReadFile(filepath.Join(string(d), key))
}

type Service struct {
	DB    *db.DB
	Store Store
}

var stages = []string{"before", "opened", "after"}
var openStatuses = []string{"assigned", "received", "quote", "repair"}

// Upload takes a multipart form with stage, caption and file.
func (s *Service) Upload(r *http.Request) (any, error) {
	orderID, err := core.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	a := core.ActorFrom(r.Context())
	if a.MakerID != nil || !a.Can("order.repair") {
		return nil, core.Forbidden
	}
	r.Body = http.MaxBytesReader(nil, r.Body, maxBytes+1<<20)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		return nil, core.Invalid("too_large", "file")
	}
	defer r.MultipartForm.RemoveAll()
	stage := r.FormValue("stage")
	if !slices.Contains(stages, stage) {
		return nil, core.Invalid("invalid", "stage")
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		return nil, core.Invalid("required", "file")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, core.Invalid("too_large", "file")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width*cfg.Height > maxPixels {
		return nil, core.Invalid("not_a_photo", "file")
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	key := hash[:2] + "/" + hash
	out := struct {
		ID int64 `json:"id"`
	}{}
	err = s.DB.As(r.Context(), a, "order.repair", func(tx pgx.Tx) error {
		var makerID int64
		var status string
		if err := tx.QueryRow(r.Context(), `select maker_id, status from work_orders where id = $1 for update`, orderID).Scan(&makerID, &status); err != nil {
			return err
		}
		if !slices.Contains(openStatuses, status) {
			return core.Conflict("not_allowed_now")
		}
		// The file is written first: a leftover file is harmless, a row without one is not.
		if err := s.Store.Put(r.Context(), key, data); err != nil {
			return err
		}
		err := tx.QueryRow(r.Context(), `insert into photos (order_id, maker_id, stage, caption, sha256, storage_key, mime, bytes, uploaded_by)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9) on conflict (order_id, stage, sha256) do nothing returning id`,
			orderID, makerID, stage, strings.TrimSpace(r.FormValue("caption")), hash, key, "image/"+format, len(data), a.UserID).Scan(&out.ID)
		if errors.Is(err, pgx.ErrNoRows) { // the same photo sent twice
			return tx.QueryRow(r.Context(), `select id from photos where order_id = $1 and stage = $2 and sha256 = $3`, orderID, stage, hash).Scan(&out.ID)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Serve sends a photo to anyone who may read its order. Makers get a copy
// without metadata, because phones write the customer's location into it.
func (s *Service) Serve(w http.ResponseWriter, r *http.Request) {
	id, err := core.PathID(r, "id")
	a := core.ActorFrom(r.Context())
	var key, mime string
	if err == nil {
		err = s.DB.As(r.Context(), a, "order.read", func(tx pgx.Tx) error {
			return tx.QueryRow(r.Context(), `select storage_key, mime from photos where id = $1`, id).Scan(&key, &mime)
		})
	}
	var data []byte
	if err == nil {
		data, err = s.Store.Get(r.Context(), key)
	}
	if err == nil && a.MakerID != nil {
		data, err = StripMetadata(data, mime)
	}
	if err != nil {
		core.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(data)
}
