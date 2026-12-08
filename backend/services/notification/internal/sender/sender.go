// Package sender is where a message leaves notification: the provider, behind one interface.
package sender

import (
	"context"
	"errors"
	"log/slog"
)

// ErrPermanent wraps a failure that trying again cannot change (the provider refused the message itself).
var ErrPermanent = errors.New("refused by the provider")

// Message is one message to one phone. TrackingID is the row's id: the same on every attempt of it.
type Message struct {
	TrackingID, Phone, TemplateKey, Locale string
	Params                                 map[string]string
}

// Sender sends a message and returns the provider's id for it.
type Sender interface {
	Send(ctx context.Context, m Message) (providerID string, err error)
}

// Log is the dev sender: it only logs which message went to which order, never the phone.
type Log struct{ Logger *slog.Logger }

// Send logs the message and "sends" it.
func (l Log) Send(ctx context.Context, m Message) (string, error) {
	l.Logger.InfoContext(ctx, "notification sent (log sender)", "tracking_id", m.TrackingID, "template", m.TemplateKey, "locale", m.Locale, "params", m.Params)
	return "log-" + m.TrackingID, nil
}
