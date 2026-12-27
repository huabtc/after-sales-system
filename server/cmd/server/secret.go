package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"

	"aftersales/internal/auth"
	"aftersales/internal/db"
)

// secretKey reads secret_key, and on a new system makes one and saves it to the
// settings file. It never replaces a key that linked phones depend on.
func secretKey(ctx context.Context, d *db.DB, path, value string) ([]byte, error) {
	if value != "" {
		key, err := auth.ParseKey(value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return key, nil
	}
	var linked bool
	if err := d.Pool.QueryRow(ctx, `select exists (select 1 from users where totp_secret is not null)`).Scan(&linked); err != nil {
		return nil, err
	}
	if linked {
		return nil, fmt.Errorf("%s: secret_key is empty, but accounts in this database already use two-step sign-in: put the earlier key back", path)
	}
	key := make([]byte, 32)
	rand.Read(key)
	if err := saveKey(path, base64.StdEncoding.EncodeToString(key)); err != nil {
		return nil, fmt.Errorf("cannot save a new secret_key: %w", err)
	}
	slog.Info("created secret_key, keep a copy of it somewhere safe", "file", path)
	return key, nil
}

var (
	emptyKey  = regexp.MustCompile(`"secret_key"\s*:\s*""`)
	firstLine = regexp.MustCompile(`^\s*\{`)
)

// saveKey changes only secret_key and leaves the rest of the file as it was written.
func saveKey(path, key string) error {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	entry := `"secret_key": "` + key + `"`
	text := emptyKey.ReplaceAllLiteral(old, []byte(entry))
	if !emptyKey.Match(old) {
		text = firstLine.ReplaceAllLiteral(old, []byte("{\n  "+entry+","))
	}
	var c config
	if err := json.Unmarshal(text, &c); err != nil || c.SecretKey != key {
		return errors.New(path + " has an unexpected form, add secret_key by hand")
	}
	// A second file and a rename, so a crash cannot leave half a settings file.
	f, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(text)
	if err := errors.Join(err, f.Chmod(info.Mode().Perm()), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
