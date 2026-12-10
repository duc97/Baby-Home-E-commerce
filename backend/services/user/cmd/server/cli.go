package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
)

var storedPhone = regexp.MustCompile(`^\+84[0-9]{9}$`)

// cliConfig is all the role commands need: the database, none of the JWT or OTP secrets. The
// cache URL is for -enroll-passkey alone (B4.6b widened B4.6a's database-only configuration).
type cliConfig struct {
	Env          string            `env:"ENV,required"`
	DatabaseURL  config.SecretFile `env:"DATABASE_URL_FILE,required"`
	CacheURL     config.SecretFile `env:"CACHE_URL_FILE"`
	OTLPEndpoint string            `env:"OTLP_ENDPOINT"` // where the staff_change_total of a command is pushed; empty = none
}

// roles runs -bootstrap-admin, -grant-admin, -revoke-role or -enroll-passkey against the database, for the
// phone on the first line of in (stdin, so it is in no process list or shell history). Exit codes:
// 0 done, 1 refused or failed, 2 bad usage (checked before connecting). Every change is audited with the
// request id "cli-<uuid>", which is also on the log lines; refusals and failures are only logged.
// -enroll-passkey prints the enrollment code as the first line of stdout and puts it in no log line: it is a secret for 15 minutes.
func roles(ctx context.Context, cfg cliConfig, in io.Reader, bootstrap, grantAdmin bool, revokeRole string, enroll bool) int {
	chosen := 0
	for _, on := range []bool{bootstrap, grantAdmin, revokeRole != "", enroll} {
		if on {
			chosen++
		}
	}
	if chosen != 1 {
		fmt.Fprintln(os.Stderr, "exactly one of -bootstrap-admin, -grant-admin, -revoke-role and -enroll-passkey is required")
		return 2
	}
	if enroll && cfg.CacheURL.Path() == "" {
		fmt.Fprintln(os.Stderr, "-enroll-passkey needs USER_CACHE_URL_FILE")
		return 2
	}
	if revokeRole != "" && !model.ValidRole(revokeRole) {
		fmt.Fprintf(os.Stderr, "-revoke-role: %q is not ADMIN, CONTENT_EDITOR or SUPPORT\n", revokeRole)
		return 2
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		fmt.Fprintln(os.Stderr, "read the phone from stdin:", err)
		return 2
	}
	phone, err := model.NormalizePhone(strings.TrimSpace(line))
	// A revoke must reach any stored number, also one whose prefix is no longer a valid mobile one
	// (it is the way out of a lost admin): it takes the E.164 form as it is stored.
	if err != nil && revokeRole != "" && storedPhone.MatchString(strings.TrimSpace(line)) {
		phone, err = strings.TrimSpace(line), nil
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "stdin must hold one Vietnamese mobile phone number")
		return 2
	}
	logger, err := logging.New(os.Stdout, logging.Config{Service: serviceName, Env: cfg.Env})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL, postgres.Options{MaxConns: 1})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer pool.Close()

	ctx = logging.WithRequestID(ctx, "cli-"+uuid.NewString())
	store := repository.NewRoles(pool)
	var id, action string
	switch {
	case enroll:
		action = "cli_enroll_code"
		id, err = enrollCode(ctx, store, cfg.CacheURL, phone)
	case grantAdmin:
		action = "cli_grant_admin"
		id, err = store.GrantAdmin(ctx, phone)
	case revokeRole == "":
		action = "cli_bootstrap"
		id, err = store.Bootstrap(ctx, phone)
	default:
		action = "cli_revoke"
		if id, err = store.Revoke(ctx, phone, revokeRole); err == nil {
			endSessions(ctx, logger, cfg.CacheURL, id)
		}
	}
	code := report(ctx, logger, err, id, service.MaskPhone(phone), revokeRole, enroll, grantAdmin)
	if code == 0 {
		announce(ctx, logger, cfg.OTLPEndpoint, action)
	}
	return code
}

// republishConsents runs -republish-consents: every current consent of every ACTIVE account is written to the outbox again, for
// tracking (B8.6), which has to know who agreed before it existed. Exit codes: 0 done, 1 failed.
func republishConsents(ctx context.Context, cfg cliConfig) int {
	logger, err := logging.New(os.Stdout, logging.Config{Service: serviceName, Env: cfg.Env})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL, postgres.Options{MaxConns: 1})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer pool.Close()
	ctx = logging.WithRequestID(ctx, "cli-"+uuid.NewString())
	n, err := repository.NewProfile(pool).RepublishConsents(ctx)
	if err != nil {
		logger.ErrorContext(ctx, "consents not republished", "written_before_failing", n, "error", err)
		return 1
	}
	logger.InfoContext(ctx, "consents republished", "events", n)
	return 0
}

// announce counts a done command in staff_change_total, which the StaffRoleChanged alert watches (the command line has no
// other way to reach the alerts: it is not a server). Best effort, and the flush at shutdown gives up after 5 s.
func announce(ctx context.Context, logger *slog.Logger, endpoint, action string) {
	stop, err := telemetry.Start(ctx, logger, serviceName, logging.Version(), endpoint, "", 0)
	if err != nil {
		return
	}
	telemetry.Count(ctx, "staff_change_total", "action", action)
	_ = stop(context.Background())
}

// endSessions kills the account's live sessions through the epoch marker. Best effort: the role is already gone, so a failure
// (or no cache configured) only leaves the old sessions to die at their next refresh, within 5 minutes.
func endSessions(ctx context.Context, logger *slog.Logger, cacheURL config.SecretFile, userID string) {
	if cacheURL.Path() == "" {
		logger.WarnContext(ctx, "sessions not ended: no USER_CACHE_URL_FILE", "user_id", userID)
		return
	}
	c, err := cache.Open(cacheURL)
	if err == nil {
		defer func() { _ = c.Close() }()
		err = service.EndSessions(ctx, c, userID)
	}
	if err != nil {
		logger.WarnContext(ctx, "sessions not ended", "user_id", userID, "error", err)
	}
}

// enrollCode audits the issue, commits, and only then stores the code and prints it: a failed
// store leaves an audit row for a code nobody has, which is harmless.
func enrollCode(ctx context.Context, store *repository.Roles, cacheURL config.SecretFile, phone string) (string, error) {
	c, err := cache.Open(cacheURL)
	if err != nil {
		return "", err
	}
	defer func() { _ = c.Close() }()
	id, err := store.EnrollCode(ctx, phone)
	if err != nil {
		return "", err
	}
	code, err := service.NewEnrollCode(ctx, c, id)
	if err != nil {
		return "", fmt.Errorf("store the enrollment code: %w", err)
	}
	fmt.Println(code)
	return id, nil
}

func report(ctx context.Context, logger *slog.Logger, err error, id, target, revokeRole string, enroll, grantAdmin bool) int {
	switch {
	case err == nil && enroll:
		logger.InfoContext(ctx, "enrollment code issued", "user_id", id, "target", target, "valid_for", model.EnrollCodeTTL.String())
	case err == nil && grantAdmin:
		logger.InfoContext(ctx, "admin granted", "user_id", id, "target", target)
	case err == nil && revokeRole == "":
		logger.InfoContext(ctx, "admin bootstrapped", "user_id", id, "target", target)
	case err == nil:
		logger.InfoContext(ctx, "role revoked", "user_id", id, "target", target, "role", revokeRole)
	case errors.Is(err, model.ErrAdminExists), errors.Is(err, model.ErrNotFound), errors.Is(err, model.ErrRoleExists), errors.Is(err, model.ErrAdminLimit):
		logger.ErrorContext(ctx, "refused", "reason", err.Error(), "target", target)
		return 1
	default:
		logger.ErrorContext(ctx, "failed", "error", err, "target", target)
		return 1
	}
	return 0
}
