package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
	"github.com/google/uuid"
)

const adminListPage = 50

// likeEscaper makes q literal inside a LIKE pattern.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// ListAdminProducts implements service.AdminRepository: one page of products in the statuses, most recently changed first;
// next is the token of the page after it ("" at the end). q is "" or what queries/admin.sql describes.
func (r *Admin) ListAdminProducts(ctx context.Context, f model.AdminProductFilter, token string) (out []model.ProductRow, next string, err error) {
	q := f.Q
	p := sqlcdb.ListAdminProductsParams{Q: q, QLike: likeEscaper.Replace(q), Statuses: f.Statuses, OnlyOutOfStock: f.OnlyOutOfStock, MaxRows: adminListPage + 1}
	if f.BrandID != "" {
		p.BrandID = &f.BrandID
	}
	if f.CategoryID != "" {
		p.CategoryID = &f.CategoryID
	}
	if id, perr := uuid.Parse(q); perr == nil {
		s := id.String()
		p.ProductID = &s
	}
	if p.AfterAt, p.AfterID, err = cursorOf(token); err != nil {
		return nil, "", err
	}
	rows, err := r.q.ListAdminProducts(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("list admin products: %w", err)
	}
	if len(rows) > adminListPage {
		next, rows = tokenOf(rows[adminListPage-1].UpdatedAt, rows[adminListPage-1].ID), rows[:adminListPage]
	}
	for _, v := range rows {
		out = append(out, model.ProductRow{ID: v.ID, Version: v.Version, Name: v.Name, MatchedSku: v.MatchedSkuCode, Status: model.ProductStatus(v.Status),
			UpdatedAt: v.UpdatedAt, SellingPrice: v.SellingPrice, OnSchedule: v.OnSchedule, ActiveSkus: v.StActiveSkus,
			TotalSkus: v.StTotalSkus, OutOfStock: v.StOutOfStockSkus, Available: v.StAvailable})
	}
	return out, next, nil
}

// SearchAdminSkus implements service.AdminRepository: at most 20 SKUs by code.
func (r *Admin) SearchAdminSkus(ctx context.Context, q string) ([]model.SkuHit, error) {
	rows, err := r.q.SearchAdminSkus(ctx, sqlcdb.SearchAdminSkusParams{Q: &q, QLike: likeEscaper.Replace(q)})
	if err != nil {
		return nil, fmt.Errorf("search admin skus: %w", err)
	}
	out := make([]model.SkuHit, len(rows))
	for i, v := range rows {
		out[i] = model.SkuHit{ID: v.ID, Code: v.SkuCode, ProductID: v.ProductID, ProductName: v.ProductName}
	}
	return out, nil
}

// ListTaxonomy implements service.AdminRepository: every brand, and every category with its depth, parents first.
func (r *Admin) ListTaxonomy(ctx context.Context) ([]model.AdminBrand, []model.AdminCategory, error) {
	bs, err := r.q.ListAdminBrands(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list brands: %w", err)
	}
	cs, err := r.q.ListAdminCategories(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list categories: %w", err)
	}
	brands := make([]model.AdminBrand, len(bs))
	for i, b := range bs {
		brands[i] = model.AdminBrand{ID: b.ID, Name: b.Name}
	}
	cats := make([]model.AdminCategory, len(cs))
	for i, c := range cs {
		cats[i] = model.AdminCategory{ID: c.ID, Name: c.Name, Depth: c.Depth}
	}
	return brands, cats, nil
}
