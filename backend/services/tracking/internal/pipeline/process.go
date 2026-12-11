// Package pipeline turns the NATS events tracking listens to into Kafka records for the AI side (docs/backend-plan.html §5.8, B8.6).
// A message is acknowledged only after Kafka confirmed every record it made (acks=all), so a dead Kafka delays events and loses none.
// What can never succeed goes to the dead-letter topic with its original bytes, to be replayed once fixed; what is skipped on
// purpose (no consent, no person to name) is counted and not a failure.
package pipeline

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	analyticsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/analytics/v1"
	cartv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/cart/v1"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/catalog/v1"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/order/v1"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
)

// The topics tracking writes (docs/database-design.html §9).
const (
	TopicCommerce = "commerce-events.v1"
	TopicConsent  = "user-consent.v1"
	TopicPrivacy  = "user-privacy.v1"
	TopicProfile  = "user-profile.v1"
	TopicItems    = "catalog-items.v1"
	TopicDLQ      = "commerce-events.dlq"
)

const (
	schemaVersion = 1
	personalize   = "PERSONALIZATION"
	// consentLag is how recent an event must be for a missing grant to mean "it may not have reached the table yet": the event is retried, not skipped.
	consentLag = 15 * time.Second
	// MinKeyBytes is the shortest HMAC key accepted.
	MinKeyBytes = 32
)

// sharedPurposes are the consents the AI side hears of; the sign-up TERMS are not for it.
var sharedPurposes = []userv1.ConsentPurpose{userv1.ConsentPurpose_CONSENT_PURPOSE_PERSONALIZATION, userv1.ConsentPurpose_CONSENT_PURPOSE_MARKETING, userv1.ConsentPurpose_CONSENT_PURPOSE_CHILD_DATA}

var (
	meter     = otel.Meter("tracking")
	skipped   = must(meter.Int64Counter("tracking_events_skipped_total", metric.WithDescription("events left out on purpose, by reason")))
	deadCount = must(meter.Int64Counter("tracking_dead_letters_total", metric.WithDescription("messages written to the dead-letter topic")))
	retries   = must(meter.Int64Counter("tracking_write_retries_total", metric.WithDescription("server events not written yet, given back to NATS to retry, by consumer")))
	latency   = must(meter.Float64Histogram("tracking_write_delay_seconds", metric.WithUnit("s"), metric.WithDescription("from occurred_at to Kafka's confirmation")))
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// Producer is what tracking needs of a Kafka client; *kgo.Client is one.
type Producer interface {
	ProduceSync(ctx context.Context, rs ...*kgo.Record) kgo.ProduceResults
}

// Consents answers the questions of the consent table, which is keyed by the user's code (Pseudonym), as the topic is.
type Consents interface {
	Allows(userID, purpose string, eventTime time.Time) bool
	Known(userID, purpose string) bool
	Newer(userID, purpose string, at time.Time) bool
}

// Processor handles one NATS message at a time.
type Processor struct {
	Producer       Producer
	Consents       Consents
	Key            []byte        // the HMAC key behind every user_id written to Kafka; at least MinKeyBytes
	ProduceTimeout time.Duration // how long one write may take before the message is retried later
	Now            func() time.Time
	Logger         *slog.Logger
}

// permanent marks a failure that retrying cannot fix: the message goes to the dead-letter topic.
type permanent struct{ error }

func (p permanent) Unwrap() error { return p.error }

// IsPermanent reports whether err is a failure of the message itself.
func IsPermanent(err error) bool { var p permanent; return errors.As(err, &p) }

func bad(format string, a ...any) error { return permanent{fmt.Errorf(format, a...)} }

// Pseudonym is the code of a user in Kafka. Callers never pass an empty id (every such user would share one code).
func (p *Processor) Pseudonym(userID string) string {
	m := hmac.New(sha256.New, p.Key)
	m.Write([]byte(userID))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Handle processes a message and, when it can never succeed, writes it to the dead-letter topic. A nil return means the message
// is done and may be acknowledged; an error means "try again later".
func (p *Processor) Handle(ctx context.Context, subject, msgID string, data []byte) error {
	err := p.Process(ctx, subject, data)
	if !IsPermanent(err) {
		return err
	}
	p.Logger.Error("message cannot be translated: dead-lettered", "subject", subject, "nats_msg_id", msgID, "error", err)
	rec := &kgo.Record{Topic: TopicDLQ, Key: []byte(msgID), Value: data, Headers: []kgo.RecordHeader{
		{Key: "subject", Value: []byte(subject)}, {Key: "error", Value: []byte(err.Error())}, {Key: "nats_msg_id", Value: []byte(msgID)}}}
	if werr := p.produce(ctx, rec); werr != nil {
		return fmt.Errorf("dead-letter: %w", werr)
	}
	deadCount.Add(ctx, 1, metric.WithAttributes(attribute.String("subject", subject)))
	return nil
}

// Process translates one message and writes it. It returns a permanent error for a message that is wrong in itself, any other
// error for one that may work later, and nil when the message was written or deliberately skipped.
func (p *Processor) Process(ctx context.Context, subject string, data []byte) error {
	switch subject {
	case "consent.changed":
		return p.consentChanged(ctx, data)
	case "user.deleted":
		return p.userDeleted(ctx, data)
	case "user.profile_changed":
		return p.profileChanged(ctx, data)
	case "catalog.product_changed":
		return p.productChanged(ctx, data)
	}
	ev, user, err := decodeCommerce(subject, data)
	if err != nil {
		return err
	}
	if user == "" { // a deleted account, or an event from before the field existed: no one to attribute it to
		skip(ctx, "no_user")
		return nil
	}
	at := ev.GetOccurredAt().AsTime()
	code := p.Pseudonym(user)
	if !p.Consents.Allows(code, personalize, at) {
		if !p.Consents.Known(code, personalize) && p.Now().Sub(at) < consentLag { // no answer at all yet: it may be on its way to the table
			return errors.New("no consent yet for a recent event: retrying")
		}
		skip(ctx, "no_consent")
		return nil
	}
	ev.UserId = code
	ev.ReceivedAt = timestamppb.New(p.Now())
	val, err := proto.Marshal(ev)
	if err != nil {
		return bad("marshal: %w", err)
	}
	if err := p.produce(ctx, &kgo.Record{Topic: TopicCommerce, Key: []byte(ev.UserId), Value: val}); err != nil {
		return err
	}
	latency.Record(ctx, p.Now().Sub(at).Seconds(), metric.WithAttributes(attribute.String("event_type", ev.EventType)))
	return nil
}

func (p *Processor) consentChanged(ctx context.Context, data []byte) error {
	var e userv1.ConsentChanged
	if err := proto.Unmarshal(data, &e); err != nil {
		return bad("decode consent.changed: %w", err)
	}
	if err := needUser(e.GetEventId(), e.GetOccurredAt(), e.GetUserId()); err != nil {
		return err
	}
	if !isShared(e.GetPurpose()) {
		if e.GetPurpose() == userv1.ConsentPurpose_CONSENT_PURPOSE_UNSPECIFIED {
			return bad("consent.changed without a purpose")
		}
		skip(ctx, "not_shared")
		return nil
	}
	return p.writeConsent(ctx, e.GetEventId(), e.GetUserId(), e.GetPurpose(), e.GetGranted(), e.GetOccurredAt())
}

func (p *Processor) userDeleted(ctx context.Context, data []byte) error {
	var e userv1.UserDeleted
	if err := proto.Unmarshal(data, &e); err != nil {
		return bad("decode user.deleted: %w", err)
	}
	if err := needUser(e.GetEventId(), e.GetOccurredAt(), e.GetUserId()); err != nil {
		return err
	}
	code := p.Pseudonym(e.GetUserId())
	val, _ := proto.Marshal(&analyticsv1.AccountDeleted{EventId: e.GetEventId(), OccurredAt: e.GetOccurredAt(), UserId: code})
	recs := []*kgo.Record{{Topic: TopicPrivacy, Key: []byte(code), Value: val}, {Topic: TopicProfile, Key: []byte(code)}} // no value: the tombstone
	for _, purpose := range sharedPurposes {                                                                              // a deleted account agrees to nothing, so the table and the AI side stop treating it as a grant
		if !p.Consents.Newer(code, purposeName(purpose), e.GetOccurredAt().AsTime()) {
			recs = append(recs, p.consentRecord(e.GetEventId(), code, purpose, false, e.GetOccurredAt()))
		}
	}
	return p.produce(ctx, recs...)
}

// productChanged writes the state of a product as it is: it says nothing about a person, so there is no consent to ask, and the
// last record of a product is the one the compaction keeps.
func (p *Processor) productChanged(ctx context.Context, data []byte) error {
	var e catalogv1.ProductChanged
	if err := proto.Unmarshal(data, &e); err != nil {
		return bad("decode catalog.product_changed: %w", err)
	}
	if err := need(e.GetEventId(), e.GetOccurredAt()); err != nil {
		return err
	}
	if _, err := uuid.Parse(e.GetProductId()); err != nil {
		return bad("product_id %q is not a uuid", e.GetProductId())
	}
	val, err := proto.Marshal(&analyticsv1.ItemRecord{EventId: e.GetEventId(), OccurredAt: e.GetOccurredAt(), ProductId: e.GetProductId(), Status: e.GetStatus(),
		NameVi: e.GetNameVi(), SlugVi: e.GetSlugVi(), NameEn: e.GetNameEn(), SlugEn: e.GetSlugEn(), CategoryId: e.GetCategoryId(), BrandId: e.GetBrandId(),
		AgeMinMonths: e.GetAgeMinMonths(), AgeMaxMonths: e.GetAgeMaxMonths(), ListPriceVnd: e.GetListPriceVnd(), SalePriceVnd: e.GetSalePriceVnd(), InStock: e.GetInStock()})
	if err != nil {
		return bad("marshal: %w", err)
	}
	return p.produce(ctx, &kgo.Record{Topic: TopicItems, Key: []byte(e.GetProductId()), Value: val})
}

// profileBands are the age bands user-profile.v1 may hold (the catalog's).
var profileBands = []string{"0-6", "6-12", "12-36", "36-72"}

// profileChanged writes the bands of the event, or a tombstone when there are none. user already decided what may be shared (it is empty
// unless PERSONALIZATION and CHILD_DATA are both granted in its database) and sends events in order, so the consent table is not asked:
// asking would only add a way to be wrong while it lags behind a fresh grant.
func (p *Processor) profileChanged(ctx context.Context, data []byte) error {
	var e userv1.UserProfileChanged
	if err := proto.Unmarshal(data, &e); err != nil {
		return bad("decode user.profile_changed: %w", err)
	}
	if err := needUser(e.GetEventId(), e.GetOccurredAt(), e.GetUserId()); err != nil {
		return err
	}
	for _, b := range e.GetAgeBands() {
		if !slices.Contains(profileBands, b) {
			return bad("unknown age band %q", b)
		}
	}
	code := p.Pseudonym(e.GetUserId())
	rec := &kgo.Record{Topic: TopicProfile, Key: []byte(code)}
	if len(e.GetAgeBands()) > 0 {
		val, err := proto.Marshal(&analyticsv1.ProfileRecord{EventId: e.GetEventId(), OccurredAt: e.GetOccurredAt(), UserId: code, AgeBands: e.GetAgeBands()})
		if err != nil {
			return bad("marshal: %w", err)
		}
		rec.Value = val
	}
	return p.produce(ctx, rec)
}

func (p *Processor) writeConsent(ctx context.Context, eventID, userID string, purpose userv1.ConsentPurpose, granted bool, at *timestamppb.Timestamp) error {
	code := p.Pseudonym(userID)
	if p.Consents.Newer(code, purposeName(purpose), at.AsTime()) { // a late, older answer would override a newer one in the compacted topic
		skip(ctx, "superseded")
		return nil
	}
	return p.produce(ctx, p.consentRecord(eventID, code, purpose, granted, at))
}

func (p *Processor) consentRecord(eventID, code string, purpose userv1.ConsentPurpose, granted bool, at *timestamppb.Timestamp) *kgo.Record {
	name := purposeName(purpose)
	val, _ := proto.Marshal(&analyticsv1.ConsentRecord{EventId: eventID, OccurredAt: at, UserId: code, Purpose: name, Granted: granted})
	return &kgo.Record{Topic: TopicConsent, Key: []byte(code + ":" + name), Value: val}
}

// produce writes the records and returns once Kafka confirmed all of them. A record that can never be stored (too large) is a
// permanent failure; anything else, a dead broker included, is retried later.
func (p *Processor) produce(ctx context.Context, recs ...*kgo.Record) error {
	ctx, cancel := context.WithTimeout(ctx, p.ProduceTimeout)
	defer cancel()
	err := p.Producer.ProduceSync(ctx, recs...).FirstErr()
	switch {
	case err == nil:
		return nil
	case errors.Is(err, kerr.MessageTooLarge):
		return bad("kafka refused the record: %w", err)
	}
	return fmt.Errorf("produce: %w", err)
}

func skip(ctx context.Context, reason string) {
	skipped.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason)))
}

func isShared(p userv1.ConsentPurpose) bool {
	for _, s := range sharedPurposes {
		if s == p {
			return true
		}
	}
	return false
}

func purposeName(p userv1.ConsentPurpose) string {
	return p.String()[len("CONSENT_PURPOSE_"):]
}

// need checks what every event must carry.
func need(eventID string, at *timestamppb.Timestamp) error {
	if _, err := uuid.Parse(eventID); err != nil {
		return bad("event_id %q is not a uuid", eventID)
	}
	if at == nil {
		return bad("no occurred_at")
	}
	return nil
}

// needUser is for the events that are about a person and have no meaning without one.
func needUser(eventID string, at *timestamppb.Timestamp, userID string) error {
	if err := need(eventID, at); err != nil {
		return err
	}
	if userID == "" {
		return bad("no user_id")
	}
	return nil
}

// decodeCommerce reads an order, wishlist or sign-in event into the record for commerce-events.v1, without the user code, and returns the real user id.
func decodeCommerce(subject string, data []byte) (*analyticsv1.CommerceEvent, string, error) {
	ce := &analyticsv1.CommerceEvent{SchemaVersion: schemaVersion}
	var (
		id, user, orderID string
		at                *timestamppb.Timestamp
	)
	switch subject {
	case "order.confirmed":
		var e orderv1.OrderConfirmed
		if err := proto.Unmarshal(data, &e); err != nil {
			return nil, "", bad("decode %s: %w", subject, err)
		}
		id, user, orderID, at = e.GetEventId(), e.GetUserId(), e.GetOrderId(), e.GetOccurredAt()
		lines := make([]*analyticsv1.OrderLine, 0, len(e.GetLines()))
		for _, l := range e.GetLines() {
			lines = append(lines, &analyticsv1.OrderLine{ProductId: l.GetProductId(), SkuId: l.GetSkuId(), Quantity: l.GetQuantity(), UnitPriceVnd: l.GetUnitPriceVnd(),
				LineTotalVnd: l.GetLineTotalVnd(), IsGift: l.GetIsGift(), IsFlashSale: l.GetIsFlashSale()})
		}
		ce.EventType, ce.Payload = "order_confirmed", &analyticsv1.CommerceEvent_OrderConfirmed{OrderConfirmed: &analyticsv1.OrderConfirmed{OrderId: orderID, Lines: lines}}
	case "order.cancelled":
		var e orderv1.OrderCancelled
		if err := proto.Unmarshal(data, &e); err != nil {
			return nil, "", bad("decode %s: %w", subject, err)
		}
		id, user, orderID, at = e.GetEventId(), e.GetUserId(), e.GetOrderId(), e.GetOccurredAt()
		ce.EventType, ce.Payload = "order_cancelled", &analyticsv1.CommerceEvent_OrderCancelled{OrderCancelled: &analyticsv1.OrderCancelled{OrderId: orderID}}
	case "order.delivered":
		var e orderv1.OrderDelivered
		if err := proto.Unmarshal(data, &e); err != nil {
			return nil, "", bad("decode %s: %w", subject, err)
		}
		id, user, orderID, at = e.GetEventId(), e.GetUserId(), e.GetOrderId(), e.GetOccurredAt()
		ce.EventType, ce.Payload = "order_delivered", &analyticsv1.CommerceEvent_OrderDelivered{OrderDelivered: &analyticsv1.OrderDelivered{OrderId: orderID}}
	case "order.returned":
		var e orderv1.OrderReturned
		if err := proto.Unmarshal(data, &e); err != nil {
			return nil, "", bad("decode %s: %w", subject, err)
		}
		id, user, orderID, at = e.GetEventId(), e.GetUserId(), e.GetOrderId(), e.GetOccurredAt()
		ce.EventType, ce.Payload = "order_returned", &analyticsv1.CommerceEvent_OrderReturned{OrderReturned: &analyticsv1.OrderReturned{OrderId: orderID, ReturnType: e.GetReturnType()}}
	case "cart.wishlist_changed":
		var e cartv1.WishlistChanged
		if err := proto.Unmarshal(data, &e); err != nil {
			return nil, "", bad("decode %s: %w", subject, err)
		}
		id, user, at = e.GetEventId(), e.GetUserId(), e.GetOccurredAt()
		item := &analyticsv1.WishlistItem{ProductId: e.GetProductId()}
		switch e.GetAction() {
		case cartv1.WishlistAction_WISHLIST_ACTION_ADDED:
			ce.EventType, ce.Payload = "wishlist_add", &analyticsv1.CommerceEvent_WishlistAdd{WishlistAdd: item}
		case cartv1.WishlistAction_WISHLIST_ACTION_REMOVED:
			ce.EventType, ce.Payload = "wishlist_remove", &analyticsv1.CommerceEvent_WishlistRemove{WishlistRemove: item}
		default:
			return nil, "", bad("wishlist_changed with action %v", e.GetAction())
		}
		if e.GetProductId() == "" {
			return nil, "", bad("wishlist_changed without a product")
		}
	case "user.logged_in":
		var e userv1.UserLoggedIn
		if err := proto.Unmarshal(data, &e); err != nil {
			return nil, "", bad("decode %s: %w", subject, err)
		}
		id, user, at = e.GetEventId(), e.GetUserId(), e.GetOccurredAt()
		if e.GetAnonymousId() == "" {
			return nil, "", bad("user.logged_in without an anonymous_id")
		}
		ce.EventType, ce.Payload = "identify", &analyticsv1.CommerceEvent_Identify{Identify: &analyticsv1.Identify{AnonymousId: e.GetAnonymousId()}}
	default:
		return nil, "", bad("no translation for subject %q", subject)
	}
	if orderID == "" && strings.HasPrefix(subject, "order.") {
		return nil, "", bad("%s without an order id", subject)
	}
	// An empty user_id is fine here: the account was deleted, and the caller skips the event.
	if err := need(id, at); err != nil {
		return nil, "", err
	}
	ce.EventId, ce.OccurredAt = id, at
	return ce, user, nil
}
