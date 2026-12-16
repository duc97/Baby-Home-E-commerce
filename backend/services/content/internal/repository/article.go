// Package repository is content's Postgres access; only it may import the sqlc-generated package.
package repository

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/repository/sqlcdb"
)

// Articles reads the articles (docs/database-design.html §6.2).
type Articles struct{ q *sqlcdb.Queries }

// NewArticles uses the pool.
func NewArticles(pool *pgxpool.Pool) *Articles { return &Articles{q: sqlcdb.New(pool)} }

// BySlug returns the published article the slug (current, renamed, or of another locale) points at, in the locale or else in vi.
func (r *Articles) BySlug(ctx context.Context, slug, locale string) (model.Article, error) {
	id, err := r.q.ResolveArticleSlug(ctx, sqlcdb.ResolveArticleSlugParams{Slug: slug, Locale: locale})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Article{}, model.ErrNotFound
	} else if err != nil {
		return model.Article{}, fmt.Errorf("resolve slug: %w", err)
	}
	row, err := r.q.GetArticle(ctx, sqlcdb.GetArticleParams{ID: id, Locale: locale})
	if errors.Is(err, pgx.ErrNoRows) { // no translation in the locale or in vi
		return model.Article{}, model.ErrNotFound
	} else if err != nil {
		return model.Article{}, fmt.Errorf("get article: %w", err)
	}
	blocks, err := model.ParseBlocks(row.Body)
	if err != nil {
		return model.Article{}, fmt.Errorf("article %s body: %w", id, err)
	}
	slugs, err := r.q.ArticleSlugs(ctx, id)
	if err != nil {
		return model.Article{}, fmt.Errorf("article slugs: %w", err)
	}
	a := model.Article{ID: row.ID, Slug: row.Slug, Locale: row.Locale, Title: row.Title, Excerpt: row.Excerpt, Blocks: blocks,
		AuthorName: row.AuthorName, AuthorRole: row.AuthorRole, TagSlug: row.TagSlug, TagName: row.TagName,
		PublishedAt: *row.PublishedAt, ReadMinutes: int32(row.ReadMinutes)} // PUBLISHED always has published_at (a CHECK)
	for _, s := range slugs {
		a.Slugs = append(a.Slugs, model.LocalizedSlug{Locale: s.Locale, Slug: s.Slug})
	}
	return a, nil
}

// List returns a page of size of the newest published articles; next is the token of the page after it ("" at the end).
func (r *Articles) List(ctx context.Context, locale string, size int32, token string) (out []model.Article, next string, err error) {
	p := sqlcdb.ListArticlesParams{Locale: locale, MaxRows: size + 1}
	if p.AfterAt, p.AfterID, err = cursorOf(token); err != nil {
		return nil, "", err
	}
	rows, err := r.q.ListArticles(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("list articles: %w", err)
	}
	if len(rows) > int(size) {
		next, rows = tokenOf(*rows[size-1].PublishedAt, rows[size-1].ID), rows[:size]
	}
	for _, v := range rows {
		out = append(out, model.Article{ID: v.ID, Slug: v.Slug, Locale: v.Locale, Title: v.Title, Excerpt: v.Excerpt,
			AuthorName: v.AuthorName, AuthorRole: v.AuthorRole, TagSlug: v.TagSlug, TagName: v.TagName,
			PublishedAt: *v.PublishedAt, ReadMinutes: int32(v.ReadMinutes)})
	}
	return out, next, nil
}

// cursorOf reads a page token: base64url of "RFC3339Nano time,uuid", the sort key of the last row of the page before.
func cursorOf(token string) (*time.Time, *string, error) {
	if token == "" {
		return nil, nil, nil
	}
	raw, derr := base64.RawURLEncoding.DecodeString(token)
	at, id, ok := strings.Cut(string(raw), ",")
	t, terr := time.Parse(time.RFC3339Nano, at)
	if derr != nil || !ok || terr != nil || uuid.Validate(id) != nil {
		return nil, nil, fmt.Errorf("%w: page token", model.ErrInvalidArgument)
	}
	return &t, &id, nil
}

// tokenOf is the page token of the page after the row (at, id).
func tokenOf(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "," + id))
}
