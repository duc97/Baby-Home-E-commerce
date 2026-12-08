// Package password hashes and checks shoppers' passwords with argon2id.
package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// The rule: 10 to 128 characters, nothing else (no composition rules, no list of common passwords yet).
const (
	MinLen = 10
	MaxLen = 128
)

// OWASP's argon2id minimum (19 MiB, 2 passes, 1 lane). One hash costs ~19 MiB while it runs, so the
// callers are the rate-limited sign-in paths only.
const (
	memoryKiB = 19 * 1024
	passes    = 2
	lanes     = 1
	saltLen   = 16
	keyLen    = 32
)

// Valid says whether p meets the rule.
func Valid(p string) bool {
	n := utf8.RuneCountInString(p)
	return n >= MinLen && n <= MaxLen && utf8.ValidString(p)
}

// Hash returns p as "$argon2id$v=19$m=…,t=…,p=…$salt$key" (standard base64 without padding).
func Hash(p string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("salt: %w", err)
	}
	key := argon2.IDKey([]byte(p), salt, passes, memoryKiB, lanes, keyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, memoryKiB, passes, lanes,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// Verify says whether p is the password that produced hash. A malformed hash is false.
func Verify(hash, p string) bool {
	parts := strings.Split(hash, "$") // "", "argon2id", "v=19", "m=..,t=..,p=..", salt, key
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	var m, t uint32
	var par uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &par); err != nil {
		return false
	}
	// Only what Hash writes: a stored value cannot make Verify allocate more than it would for a real one.
	if m != memoryKiB || t != passes || par != lanes {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) != keyLen {
		return false
	}
	got := argon2.IDKey([]byte(p), salt, t, m, par, keyLen)
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummy is a real hash of nothing anyone knows: checking against it costs what a real check costs.
var dummy = func() string {
	h, err := Hash("not a password anyone chose")
	if err != nil {
		panic(err)
	}
	return h
}()

// Spend does a check that always fails, so that "no such phone" takes as long as "wrong password".
func Spend(p string) { Verify(dummy, p) }
