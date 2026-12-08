package repository

import (
	"context"
	"fmt"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
)

// Categories implements service.CategoryRepository.
type Categories struct {
	q *sqlcdb.Queries
}

// NewCategories uses db (a pool or a transaction).
func NewCategories(db sqlcdb.DBTX) *Categories {
	return &Categories{q: sqlcdb.New(db)}
}

type categoryRow struct {
	id       string
	parentID *string
	path     []string
	sort     int32
	locale   string
	name     string
	slug     string
}

// ListActiveCategories returns every active category with a fallback translation, in that
// locale or the fallback one, roots first.
func (r *Categories) ListActiveCategories(ctx context.Context, locale model.Locale) ([]model.Category, error) {
	rows, err := r.q.ListActiveCategories(ctx, sqlcdb.ListActiveCategoriesParams{Locale: string(locale), FallbackLocale: string(model.FallbackLocale)})
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	cats := make([]categoryRow, len(rows))
	for i, row := range rows {
		cats[i] = categoryRow{row.ID, row.ParentID, row.Path, row.SortOrder, row.Locale, row.Name, row.Slug}
	}
	return r.withSlugs(ctx, cats)
}

// GetActiveCategories returns the active categories among ids, any order.
func (r *Categories) GetActiveCategories(ctx context.Context, ids []string, locale model.Locale) ([]model.Category, error) {
	rows, err := r.q.GetActiveCategoriesByIDs(ctx, sqlcdb.GetActiveCategoriesByIDsParams{Ids: ids, Locale: string(locale), FallbackLocale: string(model.FallbackLocale)})
	if err != nil {
		return nil, fmt.Errorf("get categories: %w", err)
	}
	cats := make([]categoryRow, len(rows))
	for i, row := range rows {
		cats[i] = categoryRow{row.ID, row.ParentID, row.Path, row.SortOrder, row.Locale, row.Name, row.Slug}
	}
	return r.withSlugs(ctx, cats)
}

// withSlugs maps rows and attaches every supported locale's slug, in one extra query for
// all of them.
func (r *Categories) withSlugs(ctx context.Context, rows []categoryRow) ([]model.Category, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.id
	}
	slugRows, err := r.q.GetCategorySlugs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("get category slugs: %w", err)
	}
	slugs := make(map[string][]model.LocalizedSlug, len(rows))
	for _, s := range slugRows {
		slugs[s.CategoryID] = append(slugs[s.CategoryID], model.LocalizedSlug{Locale: model.Locale(s.Locale), Slug: s.Slug})
	}
	out := make([]model.Category, len(rows))
	for i, row := range rows {
		c := model.Category{ID: row.id, Path: row.path, Locale: model.Locale(row.locale), Name: row.name,
			Slug: row.slug, SortOrder: row.sort, Slugs: everyLocale(slugs[row.id])}
		if row.parentID != nil {
			c.ParentID = *row.parentID
		}
		out[i] = c
	}
	return out, nil
}

// HasChildren reports whether the category has sub-categories; an unknown id has none.
func (r *Categories) HasChildren(ctx context.Context, id string) (bool, error) {
	has, err := r.q.CategoryHasChildren(ctx, &id)
	if err != nil {
		return false, fmt.Errorf("category has children: %w", err)
	}
	return has, nil
}
