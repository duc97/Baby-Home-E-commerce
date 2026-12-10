package ingest

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	analyticsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/analytics/v1"
)

const (
	schemaVersion = 1
	maxPast       = 24 * time.Hour // a phone that was offline can send late events, but not older than a day
	maxFuture     = 5 * time.Minute
)

// batch is what the client posts. The envelope is the batch's own; events stay raw so one that does not parse costs only itself.
type batch struct {
	AnonymousID string            `json:"anonymous_id"`
	SessionID   string            `json:"session_id"`
	Locale      string            `json:"locale"`
	Platform    string            `json:"platform"`
	AppVersion  string            `json:"app_version"`
	Consent     bool              `json:"personalization_consent"`
	Events      []json.RawMessage `json:"events"`
}

// wireEvent has typed fields only (no free-form maps beyond filters) and is decoded strictly: a field we do not know drops the event.
// A pointer marks a number or bool that must be present, because 0 and false are real answers.
type wireEvent struct {
	EventID           string            `json:"event_id"`
	EventType         string            `json:"event_type"`
	OccurredAt        string            `json:"occurred_at"`
	Path              string            `json:"path"`
	Referrer          string            `json:"referrer"`
	UTMSource         string            `json:"utm_source"`
	UTMMedium         string            `json:"utm_medium"`
	UTMCampaign       string            `json:"utm_campaign"`
	ProductID         string            `json:"product_id"`
	SKUID             string            `json:"sku_id"`
	ListType          string            `json:"list_type"`
	ListID            string            `json:"list_id"`
	SearchID          string            `json:"search_id"`
	RecommendationID  string            `json:"recommendation_id"`
	Position          *int32            `json:"position"`
	Filters           map[string]string `json:"filters"`
	Sort              string            `json:"sort"`
	DisplayedPriceVND *int64            `json:"displayed_price_vnd"`
	IsFlashSale       *bool             `json:"is_flash_sale"`
	Query             string            `json:"query"`
	ResultCount       *int32            `json:"result_count"`
	Quantity          int32             `json:"quantity"`
}

// What a type must carry (docs/backend-plan.html §5.8: without the context of a click the AI side cannot correct position bias).
const (
	needProduct = 1 << iota
	needContext // list_type, one of list_id/search_id/recommendation_id, displayed price, is_flash_sale
	needPosition
	needQuantity
	needQuery // search_id, query, result_count
	needSearchID
	needRecommendation
	needPath
)

var eventTypes = map[string]int{
	"page_view":              needPath,
	"product_impression":     needProduct | needContext | needPosition,
	"product_view":           needProduct | needContext,
	"product_click":          needProduct | needContext | needPosition,
	"add_to_cart":            needProduct | needContext | needQuantity,
	"remove_from_cart":       needProduct | needQuantity,
	"begin_checkout":         0,
	"search":                 needQuery,
	"search_result_click":    needProduct | needSearchID | needPosition,
	"recommendation_shown":   needProduct | needRecommendation,
	"recommendation_clicked": needProduct | needRecommendation,
}

var listTypes = map[string]bool{"home": true, "catalog": true, "category": true, "search": true, "related": true, "recommendation": true, "wishlist": true, "cart": true, "article": true}

var platforms = map[string]bool{"web": true, "ios": true, "android": true}

// checkEnvelope returns "" or why the whole batch is refused.
func checkEnvelope(b *batch) string {
	switch {
	case len(b.AnonymousID) < 16 || !isID(b.AnonymousID):
		return "bad_anonymous_id" // the shape is checked so the rate-limit table cannot be filled with junk; any visitor can still invent one
	case b.SessionID != "" && !isID(b.SessionID):
		return "bad_session_id"
	case b.Locale != "vi" && b.Locale != "en":
		return "bad_locale"
	case !platforms[b.Platform]:
		return "bad_platform"
	case !clean(b.AppVersion, 32):
		return "bad_app_version"
	}
	return ""
}

// convert checks one event and returns the record to write, or the reason it was dropped.
func convert(w *wireEvent, b *batch, now time.Time) (*analyticsv1.BehaviorEvent, string) {
	need, known := eventTypes[w.EventType]
	if !known {
		return nil, "unknown_type"
	}
	if _, err := uuid.Parse(w.EventID); err != nil {
		return nil, "bad_event_id"
	}
	at, err := time.Parse(time.RFC3339, w.OccurredAt)
	if err != nil || at.Before(now.Add(-maxPast)) || at.After(now.Add(maxFuture)) {
		return nil, "bad_time"
	}
	if !valuesOK(w) || missing(w, need) {
		return nil, "bad_value"
	}
	ev := &analyticsv1.BehaviorEvent{
		EventId: w.EventID, EventType: w.EventType, SchemaVersion: schemaVersion,
		OccurredAt: timestamppb.New(at), ReceivedAt: timestamppb.New(now),
		AnonymousId: b.AnonymousID, SessionId: b.SessionID, Locale: b.Locale, Platform: b.Platform, AppVersion: b.AppVersion,
		Path: w.Path, Referrer: w.Referrer, UtmSource: w.UTMSource, UtmMedium: w.UTMMedium, UtmCampaign: w.UTMCampaign,
		ProductId: w.ProductID, SkuId: w.SKUID, ListType: w.ListType, ListId: w.ListID, SearchId: w.SearchID,
		RecommendationId: w.RecommendationID, Filters: w.Filters, Sort: w.Sort, Query: w.Query, Quantity: w.Quantity,
	}
	if w.Position != nil {
		ev.Position = *w.Position
	}
	if w.DisplayedPriceVND != nil {
		ev.DisplayedPriceVnd = *w.DisplayedPriceVND
	}
	if w.IsFlashSale != nil {
		ev.IsFlashSale = *w.IsFlashSale
	}
	if w.ResultCount != nil {
		ev.ResultCount = *w.ResultCount
	}
	return ev, ""
}

// valuesOK: every string is short and free of control characters and angle brackets (the AI side may render what it reads), the ids
// are plain, list_type is one we know.
func valuesOK(w *wireEvent) bool {
	text := []struct {
		s   string
		max int
	}{{w.Path, 512}, {w.Referrer, 512}, {w.UTMSource, 100}, {w.UTMMedium, 100}, {w.UTMCampaign, 100}, {w.Sort, 50}, {w.Query, 200}}
	for _, t := range text {
		if !clean(t.s, t.max) {
			return false
		}
	}
	for _, id := range []string{w.ProductID, w.SKUID, w.ListID, w.SearchID, w.RecommendationID} {
		if id != "" && !isID(id) {
			return false
		}
	}
	if w.ListType != "" && !listTypes[w.ListType] || len(w.Filters) > 10 {
		return false
	}
	for k, v := range w.Filters {
		if !clean(k, 40) || !clean(v, 100) {
			return false
		}
	}
	return (w.Position == nil || *w.Position >= 0 && *w.Position <= 10000) &&
		(w.DisplayedPriceVND == nil || *w.DisplayedPriceVND >= 0) && (w.ResultCount == nil || *w.ResultCount >= 0) &&
		w.Quantity >= 0 && w.Quantity <= 1000
}

func missing(w *wireEvent, need int) bool {
	has := func(flag int) bool { return need&flag != 0 }
	switch {
	case has(needPath) && !strings.HasPrefix(w.Path, "/"):
	case has(needProduct) && w.ProductID == "":
	case has(needContext) && (w.ListType == "" || w.ListID == "" && w.SearchID == "" && w.RecommendationID == "" || w.DisplayedPriceVND == nil || w.IsFlashSale == nil):
	case has(needPosition) && w.Position == nil:
	case has(needQuantity) && w.Quantity < 1:
	case has(needQuery) && (w.SearchID == "" || w.Query == "" || w.ResultCount == nil):
	case has(needSearchID) && w.SearchID == "":
	case has(needRecommendation) && w.RecommendationID == "":
	default:
		return false
	}
	return true
}

// clean: valid UTF-8, at most limit bytes, no control characters, no '<' or '>'.
func clean(s string, limit int) bool {
	if len(s) > limit || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == '<' || r == '>' {
			return false
		}
	}
	return true
}

// isID: 1 to 64 of letters, digits, '-' and '_' (UUIDs, our own ids).
func isID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		letter, digit := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z', c >= '0' && c <= '9'
		if !letter && !digit && c != '-' && c != '_' {
			return false
		}
	}
	return true
}
