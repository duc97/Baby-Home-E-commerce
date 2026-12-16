// Package sender delivers OTP codes. The real channels (Zalo ZNS, SMS brandname) wait for their
// contracts (docs/backend-plan.html §13); what exists is the fallback chain and the dev sender.
package sender

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
)

// Sender is the service's Sender, declared here too so this package imports nothing of the service.
type Sender interface {
	Send(ctx context.Context, phone, code, requestID string) error
}

// ErrNoZaloAccount is what the ZNS sender returns for a phone without a Zalo account.
var ErrNoZaloAccount = errors.New("phone has no Zalo account")

// Chain tries each sender in order: ZNS, then SMS.
type Chain struct {
	senders []Sender
	log     *slog.Logger
}

// NewChain returns the chain; it needs at least one sender.
func NewChain(log *slog.Logger, senders ...Sender) (*Chain, error) {
	if len(senders) == 0 {
		return nil, errors.New("sender chain: no senders")
	}
	return &Chain{senders: senders, log: log}, nil
}

// Send falls through to the next sender only when the one before says the message was not sent
// (ErrNoZaloAccount). Any other error may hide a message that went out, and a second channel
// would send the code twice and charge twice, so it is returned as it is.
func (c *Chain) Send(ctx context.Context, phone, code, requestID string) error {
	var err error
	for _, s := range c.senders {
		if err = s.Send(ctx, phone, code, requestID); !errors.Is(err, ErrNoZaloAccount) {
			return err
		}
		c.log.InfoContext(ctx, "phone has no Zalo account, trying the next sender", "otp_request_id", requestID)
	}
	return fmt.Errorf("every otp sender declined: %w", err)
}

// Log prints the code to the service log instead of sending it: for dev only. It never prints
// the phone, so the request id is the way to tell which code is whose.
type Log struct{ log *slog.Logger }

// NewLog returns the dev sender.
func NewLog(log *slog.Logger) Log { return Log{log: log} }

// Send logs the code. The attribute is `otp`, which the logger would redact as a secret, so it is
// written into the message instead.
func (l Log) Send(ctx context.Context, _, code, requestID string) error {
	l.log.WarnContext(ctx, "DEV ONLY otp code "+code, "otp_request_id", requestID)
	return nil
}
