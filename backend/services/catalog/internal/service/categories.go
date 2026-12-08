package service

import (
	"context"
	"fmt"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// CategoryRepository is what Catalog needs from category storage.
type CategoryRepository interface {
	// ListActiveCategories returns every active category with a fallback translation, in
	// that locale or the fallback one, roots first.
	ListActiveCategories(ctx context.Context, locale model.Locale) ([]model.Category, error)
	// GetActiveCategories returns the active categories among ids, falling back as above,
	// any order.
	GetActiveCategories(ctx context.Context, ids []string, locale model.Locale) ([]model.Category, error)
	// HasChildren reports whether the category has sub-categories (an unknown id has none).
	HasChildren(ctx context.Context, id string) (bool, error)
}

// ListCategories returns every active category, roots first.
func (c *Catalog) ListCategories(ctx context.Context, locale model.Locale) ([]model.Category, error) {
	if err := checkLocale(locale); err != nil {
		return nil, err
	}
	cats, err := c.repos.Categories.ListActiveCategories(ctx, locale)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	return cats, nil
}

// GetCategories is the batch form for DataLoader: unknown or inactive ids are left out.
func (c *Catalog) GetCategories(ctx context.Context, ids []string, locale model.Locale) ([]model.Category, error) {
	if err := checkLocale(locale); err != nil {
		return nil, err
	}
	ids, err := checkBatch("category", ids)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	cats, err := c.repos.Categories.GetActiveCategories(ctx, ids, locale)
	if err != nil {
		return nil, fmt.Errorf("get %d categories: %w", len(ids), err)
	}
	return cats, nil
}
