package auth

import (
	"testing"
	"time"
)

func TestCodesMatchTheStandard(t *testing.T) {
	secret := []byte("12345678901234567890") // RFC 6238, appendix B, last six digits
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		if got := codeAt(secret, unix/codePeriod); got != want {
			t.Errorf("code at %d = %s, want %s", unix, got, want)
		}
	}
	at := time.Unix(1234567890, 0)
	for shift, ok := range map[time.Duration]bool{0: true, 30 * time.Second: true, -30 * time.Second: true, 60 * time.Second: false, -60 * time.Second: false} {
		if got := stepOf(secret, "005924", at.Add(shift)) != 0; got != ok {
			t.Errorf("accepted %v later = %v, want %v", shift, got, ok)
		}
	}
}

func TestSecretOpensOnlyForItsAccount(t *testing.T) {
	s := &Service{Key: make([]byte, 32)}
	box, err := s.seal(1, []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.unseal(1, box); err != nil || string(got) != "secret" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := s.unseal(2, box); err == nil {
		t.Fatal("another account opened the secret")
	}
}
