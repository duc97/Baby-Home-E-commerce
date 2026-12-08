// Package admin is a service's internal operations HTTP surface, served on its own port
// that Envoy never routes to (only reachable from inside the Docker networks / cluster):
//
//	GET /livez, GET /readyz       probes (package health)
//	GET /admin/log-level          current and default level
//	PUT /admin/log-level          {"level":"debug","for":"15m"} — raise or lower the level
//	                              for at most 1h, then it reverts by itself
//
// Changing the level at runtime lets you debug a live incident without restarting, which
// would wipe the very state you are trying to observe. The forced expiry exists because
// "temporarily" enabled DEBUG is otherwise forgotten and floods the logs for weeks.
package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/health"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
)

const (
	maxLevelDuration = time.Hour
	maxBodyBytes     = 1 << 10
)

// Handler serves the probes and the log-level control. level must be the *slog.LevelVar
// passed to logging.New; its value at this call is the default that changes revert to.
func Handler(h *health.Health, level *slog.LevelVar, logger *slog.Logger) http.Handler {
	lc := &levelControl{level: level, def: level.Level(), log: logging.Component(logger, "admin")}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", h.Livez)
	mux.HandleFunc("GET /readyz", h.Readyz)
	mux.HandleFunc("GET /admin/log-level", lc.get)
	mux.HandleFunc("PUT /admin/log-level", lc.put)
	return mux
}

type levelControl struct {
	level *slog.LevelVar
	def   slog.Level
	log   *slog.Logger

	mu    sync.Mutex
	timer *time.Timer
	gen   uint64 // bumped on every change: an older change's timer must not revert a newer one
	until time.Time
}

type levelChange struct {
	Level string `json:"level"`
	For   string `json:"for"`
}

func (c *levelControl) get(w http.ResponseWriter, _ *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	writeJSON(w, http.StatusOK, c.stateLocked())
}

func (c *levelControl) put(w http.ResponseWriter, r *http.Request) {
	lvl, d, err := parseChange(r, w, c.def)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	// Logged before the change, at WARN, so it is not filtered out by the new level.
	c.log.WarnContext(r.Context(), "log level changed", "from", c.level.Level().String(),
		"to", lvl.String(), "for", d.String(), "by", r.RemoteAddr)
	c.gen++
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	c.level.Set(lvl)
	c.until = time.Time{}
	if lvl != c.def {
		gen := c.gen
		c.until = time.Now().Add(d)
		c.timer = time.AfterFunc(d, func() { c.revert(gen) })
	}
	writeJSON(w, http.StatusOK, c.stateLocked())
}

func (c *levelControl) revert(gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return // superseded by a newer change
	}
	c.level.Set(c.def)
	c.until = time.Time{}
	c.timer = nil
	c.log.Info("log level reverted", "to", c.def.String())
}

func (c *levelControl) stateLocked() map[string]string {
	until := ""
	if !c.until.IsZero() {
		until = c.until.UTC().Format(time.RFC3339)
	}
	return map[string]string{"level": c.level.Level().String(), "default": c.def.String(), "until": until}
}

// parseChange validates the request: a known level, and for anything but the default a
// duration in (0, 1h].
func parseChange(r *http.Request, w http.ResponseWriter, def slog.Level) (slog.Level, time.Duration, error) {
	var req levelChange
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return 0, 0, fmt.Errorf(`body must be {"level":"debug","for":"15m"}: %w`, err)
	}
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(req.Level)); err != nil {
		return 0, 0, fmt.Errorf("unknown level %q (debug, info, warn, error)", req.Level)
	}
	if lvl == def {
		return lvl, 0, nil
	}
	if req.For == "" {
		return 0, 0, errors.New(`"for" is required when leaving the default level, e.g. "15m"`)
	}
	d, err := time.ParseDuration(req.For)
	if err != nil || d <= 0 || d > maxLevelDuration {
		return 0, 0, fmt.Errorf(`"for" must be a duration between 0 and %s, got %q`, maxLevelDuration, req.For)
	}
	return lvl, d, nil
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}
