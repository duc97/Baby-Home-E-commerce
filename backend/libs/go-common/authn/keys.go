// Package authn is every JWT in the system: the access tokens `user` signs for shoppers and the
// gateway verifies (EdDSA, published as a JWKS), and the short service tokens one service sends
// another (docs/backend-plan.html §6.1). It is the only package that imports golang-jwt (depguard),
// so the algorithm pinning and the claim checks live in one place.
//
// The two kinds never validate as each other: they have different issuers and audiences, and
// different key sets (shoppers' tokens: `user`'s published keys; service tokens: the caller
// keys the callee was given, selected by iss).
package authn

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

var b64 = base64.RawURLEncoding

// ParseSeeds reads Ed25519 private keys from text holding one 64-hex-character seed per line
// (blank lines ignored). The first is the signing key. Errors name the line, never the content.
func ParseSeeds(text string) ([]ed25519.PrivateKey, error) {
	var keys []ed25519.PrivateKey
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		seed, err := hex.DecodeString(line)
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf("key line %d: want %d hex-encoded bytes", i+1, ed25519.SeedSize)
		}
		keys = append(keys, ed25519.NewKeyFromSeed(seed))
	}
	if len(keys) == 0 {
		return nil, errors.New("no key: want one hex-encoded 32-byte seed per line")
	}
	return keys, nil
}

// keyID is the RFC 7638 thumbprint of the public key, so a kid is derived, never configured.
func keyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256([]byte(`{"crv":"Ed25519","kty":"OKP","x":"` + b64.EncodeToString(pub) + `"}`))
	return b64.EncodeToString(sum[:])
}

// jwk is the RFC 8037 form of an Ed25519 public key.
type jwk struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Kid string `json:"kid"`
	Use string `json:"use,omitempty"`
	Alg string `json:"alg,omitempty"`
}

// PublicKeyHex returns the hex public key of the first seed in text: the form a callee's trusted
// callers file holds, so a callee can be given a caller's key without ever seeing its seed.
func PublicKeyHex(seeds string) (string, error) {
	keys, err := ParseSeeds(seeds)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(keys[0].Public().(ed25519.PublicKey)), nil
}
