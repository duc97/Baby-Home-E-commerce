// Command ed25519pub reads an Ed25519 seed (64 hex characters) on stdin and prints its public key
// as hex on stdout. infra/scripts/vault.sh uses it to give a callee service a caller's public key
// without the callee, or the script's command line, ever seeing the seed:
//
//	... | go run ./tools/ed25519pub
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
)

func main() {
	if err := run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ed25519pub:", err) // never echoes the input
		os.Exit(1)
	}
}

func run(in io.Reader, out io.Writer) error {
	seed, err := io.ReadAll(io.LimitReader(in, 4<<10))
	if err != nil {
		return err
	}
	pub, err := authn.PublicKeyHex(string(seed))
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, pub)
	return err
}
