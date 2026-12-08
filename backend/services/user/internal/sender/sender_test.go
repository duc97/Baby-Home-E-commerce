package sender_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/sender"
)

type fake struct {
	err   error
	calls int
}

func (f *fake) Send(context.Context, string, string, string) error { f.calls++; return f.err }

func TestChainFallsThroughAndStopsAtTheFirstSuccess(t *testing.T) {
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	zns, sms, third := &fake{err: sender.ErrNoZaloAccount}, &fake{}, &fake{}
	chain, err := sender.NewChain(log, zns, sms, third)
	if err != nil {
		t.Fatal(err)
	}
	if err := chain.Send(context.Background(), "+84901000001", "123456", "id"); err != nil {
		t.Fatal(err)
	}
	if zns.calls != 1 || sms.calls != 1 || third.calls != 0 {
		t.Errorf("calls zns %d, sms %d, third %d; want 1, 1, 0", zns.calls, sms.calls, third.calls)
	}

	// Any other ZNS error may hide a message that went out: no SMS, no second charge.
	down, sms2 := errors.New("timeout after accepting"), &fake{}
	chain, _ = sender.NewChain(log, &fake{err: down}, sms2)
	if err := chain.Send(context.Background(), "+84901000001", "123456", "id"); !errors.Is(err, down) || sms2.calls != 0 {
		t.Errorf("generic ZNS error: %v, sms calls %d; want the error and 0", err, sms2.calls)
	}
	chain, _ = sender.NewChain(log, &fake{err: sender.ErrNoZaloAccount}, &fake{err: sender.ErrNoZaloAccount})
	if err := chain.Send(context.Background(), "+84901000001", "123456", "id"); !errors.Is(err, sender.ErrNoZaloAccount) {
		t.Errorf("every sender declining: %v", err)
	}
	if _, err := sender.NewChain(log); err == nil {
		t.Error("an empty chain was accepted")
	}
}

func TestLogSenderPrintsTheCodeAndRequestIDButNotThePhone(t *testing.T) {
	var buf bytes.Buffer
	if err := sender.NewLog(slog.New(slog.NewJSONHandler(&buf, nil))).Send(context.Background(), "+84901000001", "123456", "req1"); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "123456") || !strings.Contains(out, "req1") || strings.Contains(out, "901000001") {
		t.Errorf("log line %q: want the code and request id, never the phone", out)
	}
}
