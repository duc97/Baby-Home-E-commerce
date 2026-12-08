package service

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// Page tokens are opaque to callers: base64url of the last row's sort key. They are not
// signed — a forged token only moves the cursor within data the caller may read anyway.
// Sort `s` and sold count `c` are omitted when zero: a token issued before B2.10b has neither and
// means price ascending, so links in the wild keep working.
type pageToken struct {
	Sort  int    `json:"s,omitempty"`
	Price int64  `json:"p"`
	Sold  int32  `json:"c,omitempty"`
	ID    string `json:"i"`
}

var sortKinds = []model.ProductSort{model.SortPriceAsc, model.SortPriceDesc, model.SortBestseller}

func encodePageToken(c model.ProductCursor) string {
	b, _ := json.Marshal(pageToken{Sort: slices.Index(sortKinds, c.Sort), Price: c.ListingPrice, Sold: c.SoldCount, ID: c.ID}) // cannot fail: plain fields
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodePageToken(s string) (*model.ProductCursor, error) {
	if s == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("%w: page token is not one this service issued", model.ErrInvalidArgument)
	}
	var t pageToken
	if err := json.Unmarshal(raw, &t); err != nil || !uuidPattern.MatchString(t.ID) || t.Sort < 0 || t.Sort >= len(sortKinds) || t.Sold < 0 {
		return nil, fmt.Errorf("%w: page token is not one this service issued", model.ErrInvalidArgument)
	}
	return &model.ProductCursor{Sort: sortKinds[t.Sort], ListingPrice: t.Price, SoldCount: t.Sold, ID: t.ID}, nil
}
