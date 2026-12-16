// Package config loads a service's configuration from environment variables into a
// typed, flat struct, once at startup (docs/backend-plan.html §9.6, docs/backend-steps.html B1.1).
//
// Every variable is namespaced by service: tag `env:"DATABASE_URL_FILE"` in service
// "catalog" reads CATALOG_DATABASE_URL_FILE. Secrets only ever arrive through files:
// a key ending in _FILE names a file, Secret/SecretFile fields must use such a key, and
// the matching plain variable (CATALOG_DATABASE_URL) must not be set at all.
package config

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strings"

	"github.com/caarlos0/env/v11"
)

const fileSuffix = "_FILE"

var (
	serviceName    = regexp.MustCompile(`^[a-z]+$`)
	secretType     = reflect.TypeFor[Secret]()
	secretFileType = reflect.TypeFor[SecretFile]()
)

// Var describes one environment variable a config struct reads.
type Var struct {
	Name     string
	Default  string
	Required bool
	Secret   bool
}

type field struct {
	Var
	goName   string
	loadFile bool
	goType   reflect.Type
}

// Load reads T from the environment for the given service, reporting every missing or
// invalid variable in a single error. Call it first thing in main and exit on error.
func Load[T any](service string) (T, error) {
	var zero T
	fields, err := describe[T](service)
	if err != nil {
		return zero, err
	}
	if errs := checkSecrets(fields); len(errs) > 0 {
		return zero, errors.Join(errs...)
	}
	cfg, err := env.ParseAsWithOptions[T](env.Options{Prefix: prefix(service)})
	if err != nil {
		return zero, withVariableNames(err, fields)
	}
	return cfg, nil
}

// Vars lists every variable T reads, with the service prefix applied.
func Vars[T any](service string) ([]Var, error) {
	fields, err := describe[T](service)
	if err != nil {
		return nil, err
	}
	vars := make([]Var, len(fields))
	for i, f := range fields {
		vars[i] = f.Var
	}
	return vars, nil
}

// Example renders a .env.example for T: every variable, defaults filled in, no secrets.
func Example[T any](service string) (string, error) {
	vars, err := Vars[T](service)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString("# Generated from the service's config struct (config.Example) — do not edit by hand.\n")
	for _, v := range vars {
		var notes []string
		if v.Secret {
			notes = append(notes, "secret: path to a file holding the value")
		}
		if v.Required {
			notes = append(notes, "required")
		}
		if len(notes) > 0 {
			fmt.Fprintf(&sb, "# %s\n", strings.Join(notes, ", "))
		}
		fmt.Fprintf(&sb, "%s=%s\n", v.Name, v.Default)
	}
	return sb.String(), nil
}

func prefix(service string) string { return strings.ToUpper(service) + "_" }

func describe[T any](service string) ([]field, error) {
	if !serviceName.MatchString(service) {
		return nil, fmt.Errorf("config: service name %q must be lowercase letters only", service)
	}
	t := reflect.TypeFor[T]()
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("config: %s is not a struct", t)
	}
	fields := make([]field, 0, t.NumField())
	var errs []error
	for sf := range t.Fields() {
		tag, ok := sf.Tag.Lookup("env")
		if !ok {
			errs = append(errs, fmt.Errorf("config: field %s has no env tag (config structs are flat, one field per variable)", sf.Name))
			continue
		}
		key, opts, _ := strings.Cut(tag, ",")
		f := field{
			Var: Var{
				Name:     prefix(service) + key,
				Default:  sf.Tag.Get("envDefault"),
				Required: hasOption(opts, "required"),
				Secret:   sf.Type == secretType || sf.Type == secretFileType,
			},
			goName:   sf.Name,
			loadFile: hasOption(opts, "file"),
			goType:   sf.Type,
		}
		if err := checkSecretField(f); err != nil {
			errs = append(errs, err)
		}
		fields = append(fields, f)
	}
	return fields, errors.Join(errs...)
}

func hasOption(opts, want string) bool {
	for opt := range strings.SplitSeq(opts, ",") {
		if opt == want {
			return true
		}
	}
	return false
}

// checkSecretField enforces the file-only rule on the struct definition itself.
func checkSecretField(f field) error {
	switch {
	case f.goType == secretType && (!strings.HasSuffix(f.Name, fileSuffix) || !f.loadFile):
		return fmt.Errorf("config: %s is a Secret, so it must be a %s variable with the `file` option", f.Name, fileSuffix)
	case f.goType == secretFileType && (!strings.HasSuffix(f.Name, fileSuffix) || f.loadFile):
		return fmt.Errorf("config: %s is a SecretFile, so it must be a %s variable without the `file` option", f.Name, fileSuffix)
	}
	return nil
}

// checkSecrets refuses to start when a secret was also passed as a plain variable:
// plain env values leak through `docker inspect`, /proc/<pid>/environ and child processes.
func checkSecrets(fields []field) []error {
	var errs []error
	for _, f := range fields {
		if !strings.HasSuffix(f.Name, fileSuffix) {
			continue
		}
		plain := strings.TrimSuffix(f.Name, fileSuffix)
		if _, set := os.LookupEnv(plain); set {
			errs = append(errs, fmt.Errorf("config: %s is set, but secrets are only accepted through %s — unset %s", plain, f.Name, plain))
		}
	}
	return errs
}

// withVariableNames rewrites the library's per-field parse errors so each one names the
// environment variable to fix, not the Go field.
func withVariableNames(err error, fields []field) error {
	varByField := make(map[string]string, len(fields))
	for _, f := range fields {
		varByField[f.goName] = f.Name
	}
	var agg env.AggregateError
	if !errors.As(err, &agg) {
		return err
	}
	errs := make([]error, 0, len(agg.Errors))
	for _, e := range agg.Errors {
		var pe env.ParseError
		if errors.As(e, &pe) {
			errs = append(errs, fmt.Errorf("config: %s: %w", varByField[pe.Name], pe.Err))
			continue
		}
		errs = append(errs, fmt.Errorf("config: %w", e))
	}
	return errors.Join(errs...)
}
