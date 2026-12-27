package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"time"
)

// Codes follow RFC 6238 with the settings every authenticator app supports:
// SHA-1, six digits, a new code every 30 seconds.
const (
	codePeriod = 30
	issuer     = "After-sales"
)

var base32Key = base32.StdEncoding.WithPadding(base32.NoPadding)

func codeAt(secret []byte, step int64) string {
	h := hmac.New(sha1.New, secret)
	binary.Write(h, binary.BigEndian, step)
	sum := h.Sum(nil)
	i := sum[len(sum)-1] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[i:])&0x7fffffff)%1_000_000)
}

// stepOf returns the time step a code belongs to, or 0. One step early or late
// is accepted, because phone clocks drift.
func stepOf(secret []byte, code string, now time.Time) int64 {
	step := now.Unix() / codePeriod
	for _, s := range []int64{step, step - 1, step + 1} {
		if hmac.Equal([]byte(codeAt(secret, s)), []byte(code)) {
			return s
		}
	}
	return 0
}

func keyURI(login string, secret []byte) string {
	q := url.Values{"secret": {base32Key.EncodeToString(secret)}, "issuer": {issuer}}
	return "otpauth://totp/" + url.PathEscape(issuer+":"+login) + "?" + q.Encode()
}

// ParseKey reads the 32-byte secret_key from the settings file.
func ParseKey(s string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(key) != 32 {
		return nil, errors.New("secret_key must be 32 random bytes in base64 (make one with: openssl rand -base64 32)")
	}
	return key, nil
}

func (s *Service) cipher() (cipher.AEAD, error) {
	block, err := aes.NewCipher(s.Key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// seal ties the secret to its account, so it cannot be copied to another one.
func (s *Service) seal(user int64, secret []byte) ([]byte, error) {
	c, err := s.cipher()
	if err != nil {
		return nil, err
	}
	return c.Seal(nil, nil, secret, fmt.Appendf(nil, "totp:%d", user)), nil
}

func (s *Service) unseal(user int64, box []byte) ([]byte, error) {
	c, err := s.cipher()
	if err != nil {
		return nil, err
	}
	secret, err := c.Open(nil, nil, box, fmt.Appendf(nil, "totp:%d", user))
	if err != nil {
		return nil, fmt.Errorf("two-step secret of user %d does not open, was secret_key changed? %w", user, err)
	}
	return secret, nil
}

func newSecret() []byte {
	b := make([]byte, 20)
	rand.Read(b)
	return b
}
