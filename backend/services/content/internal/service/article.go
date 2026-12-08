// Package service holds content's use cases: reading the published articles.
package service

import (
	"context"
	"fmt"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/model"
)

const (
	defaultPage = 12
	maxPage     = 50
)

// Store is the article database (repository.Articles).
type Store interface {
	BySlug(ctx context.Context, slug, locale string) (model.Article, error)
	List(ctx context.Context, locale string, size int32, token string) ([]model.Article, string, error)
}

// Articles is the read side of the articles.
type Articles struct{ store Store }

// New returns the use cases over the store.
func New(store Store) *Articles { return &Articles{store: store} }

func validLocale(l string) error {
	if l != "vi" && l != "en" {
		return fmt.Errorf("%w: locale %q", model.ErrInvalidArgument, l)
	}
	return nil
}

// BySlug returns the published article the slug points at, in the locale or else in vi; model.ErrNotFound if there is none,
// which includes a slug that no article can have.
func (a *Articles) BySlug(ctx context.Context, slug, locale string) (model.Article, error) {
	if err := validLocale(locale); err != nil {
		return model.Article{}, err
	}
	if !model.ValidSlug(slug) { // no slug of this shape exists (the column's CHECK): a page for a mistyped URL, not an error
		return model.Article{}, model.ErrNotFound
	}
	return a.store.BySlug(ctx, slug, locale)
}

// List returns a page of the newest published articles and the token of the next one ("" at the end). size 0 is the default.
func (a *Articles) List(ctx context.Context, locale string, size int32, token string) ([]model.Article, string, error) {
	if err := validLocale(locale); err != nil {
		return nil, "", err
	}
	if size == 0 {
		size = defaultPage
	}
	if size < 0 || size > maxPage {
		return nil, "", fmt.Errorf("%w: page size %d", model.ErrInvalidArgument, size)
	}
	return a.store.List(ctx, locale, size, token)
}
