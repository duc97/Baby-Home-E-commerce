// Package model holds content's domain types and errors; nothing here knows about Postgres or gRPC.
package model

import (
	"encoding/json"
	"errors"
	"time"
)

// Errors the handler maps to connect codes.
var (
	ErrInvalidArgument = errors.New("invalid argument")
	ErrNotFound        = errors.New("not found")
)

// Article is a published article in one language. Blocks is empty in a list.
type Article struct {
	ID, Slug, Locale, Title, Excerpt string
	Slugs                            []LocalizedSlug // in every locale the article has
	Blocks                           []Block
	AuthorName, AuthorRole           string
	TagSlug, TagName                 string // the first tag by slug; empty when there is none
	PublishedAt                      time.Time
	ReadMinutes                      int32
}

// LocalizedSlug is an article's slug in one locale.
type LocalizedSlug struct{ Locale, Slug string }

// Block is one block of a body: Type is heading, text, quote or list; Text is set for all but list, Items only for list.
type Block struct {
	Type  string     `json:"type"`
	Text  string     `json:"text"`
	Items []ListItem `json:"items"`
}

// ListItem is one entry of a list block.
type ListItem struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// ParseBlocks reads a body from its stored JSON. A block that is unreadable or of a type this code does not know is dropped (a
// newer writer's, or a hand-made row): one bad block must not take the whole article down. Only a body that is not an array is an error.
func ParseBlocks(raw []byte) ([]Block, error) {
	var all []json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, err
	}
	out := make([]Block, 0, len(all))
	for _, r := range all {
		var b Block
		if json.Unmarshal(r, &b) != nil {
			continue
		}
		switch b.Type {
		case "heading", "text", "quote", "list":
			out = append(out, b)
		}
	}
	return out, nil
}
