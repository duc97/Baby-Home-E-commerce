package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"strings"
	"testing"
)

func TestThePrintedKeyIsTheSeedsPublicKey(t *testing.T) {
	seed := bytes.Repeat([]byte{7}, 32)
	var out bytes.Buffer
	if err := run(strings.NewReader(hex.EncodeToString(seed)+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	pub, err := hex.DecodeString(strings.TrimSpace(out.String()))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		t.Fatalf("output %q: %v", out.String(), err)
	}
	// Round trip: the printed key verifies what the seed's private key signs.
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), []byte("m"))
	if !ed25519.Verify(pub, []byte("m"), sig) {
		t.Error("the printed key does not verify the seed's signature")
	}
}

func TestABadSeedPrintsNothingAndIsNotEchoed(t *testing.T) {
	for _, in := range []string{"", "abcd\n", strings.Repeat("zz", 32)} {
		var out bytes.Buffer
		err := run(strings.NewReader(in), &out)
		if err == nil || out.Len() != 0 || (in != "" && strings.Contains(err.Error(), strings.TrimSpace(in))) {
			t.Errorf("%q: err = %v, out = %q", in, err, out.String())
		}
	}
}
