// Package dynconfig lets a backend service read its runtime tunables from the config service (docs/backend-steps.html
// B13.1, wave 1): the service is a device of the scope svc-<service> and follows it with libs/configclient.
//
// It is fail-static. Get never waits on the network and answers the compiled Defaults until a config has been applied,
// the request path never calls config, and a service whose config is missing, unreachable or rejected runs on its
// defaults (or the last good copy on disk) while the background loop keeps trying. With no URL the whole thing is off.
//
// A payload is applied over a copy of Defaults: a key it omits keeps its default, an unknown key is refused, then the
// caller's Validate checks the bounds. A map in T gets entries added or changed, never removed, so Validate must refuse
// keys the code does not know. T is immutable once returned by Get.
package dynconfig

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/configclient"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
)

// schema is the only payload shape so far; configclient refuses a config written above it.
const schema = 1

// Options configures a Source.
type Options[T any] struct {
	Service   string            // "gateway": the scope and the device are both svc-gateway
	URL       string            // config's device listener, http://config:8081 (the svc network, not the edge); empty turns the Source off
	TokenFile config.SecretFile // the service's device token, read at every call so it can be rotated
	DeviceID  string            // the credential's id; empty = svc-<service>. A rotation registers a new id for the same scope (config never reuses a revoked one)
	Dir       string            // holds the last good copy; default <tmp>/dynconfig-<service>
	Defaults  T                 // today's constants: what Get answers until a config is applied
	Validate  func(T) error     // the bounds; an error rejects that version, and must not echo the payload
	Logger    *slog.Logger
	Interval  time.Duration // poll interval, default 30 s (a test shortens it)
}

// Source is the service's current tunables.
type Source[T any] struct {
	o    Options[T]
	base []byte // Defaults as JSON: the deep copy every payload is decoded over
	cl   atomic.Pointer[configclient.Client[T]]
}

// New builds a Source; nothing runs until Start.
func New[T any](o Options[T]) (*Source[T], error) {
	base, err := json.Marshal(o.Defaults)
	if err != nil {
		return nil, fmt.Errorf("dynconfig: defaults: %w", err)
	}
	if o.Validate != nil {
		if err := o.Validate(o.Defaults); err != nil {
			return nil, fmt.Errorf("dynconfig: the defaults are out of bounds: %w", err)
		}
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	s := &Source[T]{o: o, base: base}
	telemetry.Gauge("config_version", s.Version, "scope", "svc-"+o.Service)
	return s, nil
}

// Version is the config version Get answers from: 0 while the defaults apply (feature off, nothing applied yet). It is the
// gauge config_version{scope}, next to the counter dynconfig_apply_total.
func (s *Source[T]) Version() int64 {
	if c := s.cl.Load(); c != nil {
		if sn := c.Current(); sn != nil {
			return sn.Version
		}
	}
	return 0
}

// Get is the running tunables: two atomic loads, no lock, no network.
func (s *Source[T]) Get() T {
	if c := s.cl.Load(); c != nil {
		if sn := c.Current(); sn != nil {
			return sn.Value
		}
	}
	return s.o.Defaults
}

// Start follows the config in the background until ctx ends. It fails only on bad options; an unreachable config service
// or a scope nobody has written yet is retried quietly (capped backoff) while Get answers the defaults.
func (s *Source[T]) Start(ctx context.Context) error {
	if s.o.URL == "" {
		return nil
	}
	if s.o.TokenFile.Path() == "" { // the device is not provisioned yet (infra/README.md): not an error, the defaults apply
		s.o.Logger.Info("config tunables are off: no device token file", "service", s.o.Service)
		return nil
	}
	if t, err := s.o.TokenFile.Read(); err == nil && strings.TrimSpace(t.Reveal()) == "" { // the Vault template renders an empty file until the operator stores the token
		s.o.Logger.Info("config tunables are off: the device token file is empty", "service", s.o.Service)
		return nil
	}
	dir := s.o.Dir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "dynconfig-"+s.o.Service)
	}
	id, device := "svc-"+s.o.Service, s.o.DeviceID
	if device == "" {
		device = id
	}
	cl, err := configclient.New(configclient.Options[T]{
		BaseURL: s.o.URL, AllowHTTP: true, DeviceID: device, ScopeID: id, Dir: dir, SchemaMax: schema, Interval: s.o.Interval, Logger: s.o.Logger,
		Token: func() string {
			t, err := s.o.TokenFile.Read()
			if err != nil {
				return ""
			}
			return t.Reveal()
		},
		Validate: s.decode,
	})
	if err != nil {
		return fmt.Errorf("dynconfig: %w", err)
	}
	go func() {
		defer cl.Close()
		for wait := 5 * time.Second; ; wait = min(2*wait, time.Minute) {
			if err := cl.Start(ctx); err == nil {
				s.cl.Store(cl)
				<-ctx.Done()
				return
			}
			s.o.Logger.Warn("config unavailable: running on the compiled defaults", "service", s.o.Service, "retry_in", wait)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	}()
	return nil
}

// Parse is what payload would become, without applying it: a service's test of its own tunables (defaults for "{}", a
// partial override, an unknown key, a value out of bounds) or a dry run of a payload before it is written.
func (s *Source[T]) Parse(payload []byte) (T, error) { return s.parse(schema, payload) }

func (s *Source[T]) decode(sch int32, payload []byte) (T, error) {
	v, err := s.parse(sch, payload)
	result := "applied"
	if err != nil {
		result = "rejected"
		s.o.Logger.Error("config rejected", "service", s.o.Service, "error", err)
	}
	telemetry.Count(context.Background(), "dynconfig_apply_total", "service", s.o.Service, "result", result)
	return v, err
}

func (s *Source[T]) parse(sch int32, payload []byte) (v T, err error) {
	if sch != schema {
		return v, fmt.Errorf("schema_version %d is not understood", sch)
	}
	if err = json.Unmarshal(s.base, &v); err != nil {
		return v, err
	}
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&v); err != nil {
		return v, fmt.Errorf("decode: %w", err)
	}
	if dec.More() {
		return v, errors.New("decode: trailing data after the object")
	}
	if s.o.Validate != nil {
		err = s.o.Validate(v)
	}
	return v, err
}

// Duration is a time.Duration that reads and writes as "200ms" or "5m" in a payload.
type Duration time.Duration

// MarshalText writes the duration as Go prints it.
func (d Duration) MarshalText() ([]byte, error) { return []byte(time.Duration(d).String()), nil }

// UnmarshalText reads what time.ParseDuration reads.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	*d = Duration(v)
	return err
}
