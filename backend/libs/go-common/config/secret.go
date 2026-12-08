package config

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
)

const redacted = "[REDACTED]"

// Secret is a secret value loaded once at startup from a <NAME>_FILE variable.
// Every formatting, encoding and slog path prints [REDACTED]; Reveal returns the value.
type Secret struct {
	value string
}

// Reveal returns the secret value. Keep calls next to where the value is used.
func (s Secret) Reveal() string { return s.value }

// String keeps the value out of %v, %s and fmt.Print.
func (s Secret) String() string { return redacted }

// GoString keeps the value out of %#v.
func (s Secret) GoString() string { return redacted }

// MarshalText keeps the value out of JSON and any text encoding.
func (s Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// LogValue keeps the value out of slog, whatever the handler.
func (s Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

// UnmarshalText receives the file content when the field uses the `file` option.
func (s *Secret) UnmarshalText(text []byte) error {
	s.value = trimNewline(string(text))
	return nil
}

// SecretFile is the path to a file holding a secret that may be rotated while the
// process runs (e.g. a Vault Agent rendered credential). Read returns the current content.
type SecretFile struct {
	path string
}

// Path returns the file path; it is not secret.
func (f SecretFile) Path() string { return f.path }

// String shows the path (never the content), e.g. in the startup config log line.
func (f SecretFile) String() string { return f.path }

// MarshalText shows the path in JSON for the same reason.
func (f SecretFile) MarshalText() ([]byte, error) { return []byte(f.path), nil }

// Read returns the file's current content.
func (f SecretFile) Read() (Secret, error) {
	b, err := os.ReadFile(f.path)
	if err != nil {
		return Secret{}, fmt.Errorf("read secret file: %w", err)
	}
	return Secret{value: trimNewline(string(b))}, nil
}

// UnmarshalText fails fast at startup if the file cannot be read.
func (f *SecretFile) UnmarshalText(text []byte) error {
	path := string(text)
	fh, err := os.Open(path) // #nosec G304 -- the path is operator-supplied configuration
	if err != nil {
		return fmt.Errorf("secret file is not readable: %w", err)
	}
	f.path = path
	return fh.Close()
}

// Files written with `echo` end with a newline that is not part of the secret.
func trimNewline(s string) string { return strings.TrimRight(s, "\r\n") }
