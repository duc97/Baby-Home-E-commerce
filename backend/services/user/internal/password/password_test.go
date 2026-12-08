package password_test

import (
	"strings"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/password"
)

func TestHashAndVerify(t *testing.T) {
	h, err := password.Hash("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("hash = %q", h)
	}
	if !password.Verify(h, "correct horse battery") {
		t.Error("the right password was refused")
	}
	for name, bad := range map[string]string{"wrong": "correct horse batterY", "empty": ""} {
		if password.Verify(h, bad) {
			t.Errorf("%s password accepted", name)
		}
	}
	h2, _ := password.Hash("correct horse battery")
	if h == h2 {
		t.Error("two hashes of one password are equal: the salt is not random")
	}
}

func TestVerifyRefusesWhatHashDidNotWrite(t *testing.T) {
	for name, h := range map[string]string{
		"empty":         "",
		"not argon":     "$2a$10$abcdefghijklmnopqrstuuabcdefghijklmnopqrstuvwxyz0123",
		"huge memory":   "$argon2id$v=19$m=4194304,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"short parts":   "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA",
		"bad key":       "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$!!!",
		"wrong version": "$argon2id$v=16$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	} {
		if password.Verify(h, "anything at all") {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestValid(t *testing.T) {
	for p, want := range map[string]bool{
		"":                       false,
		"123456789":              false, // 9
		"1234567890":             true,
		strings.Repeat("a", 128): true,
		strings.Repeat("a", 129): false,
		strings.Repeat("ạ", 10):  true, // runes, not bytes
		strings.Repeat("ạ", 9):   false,
		"mật khẩu của mẹ bé":     true,
		string([]byte{0xff, 0xfe}) + strings.Repeat("a", 10): false,
	} {
		if got := password.Valid(p); got != want {
			t.Errorf("Valid(%q) = %v, want %v", p, got, want)
		}
	}
}
