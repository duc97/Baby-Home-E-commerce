package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/service"
)

// value is one value of an axis; pos is its 1-based position, which goes into a SKU's code.
type value struct {
	id, optionID string
	pos          int
	labels       map[model.Locale]string
}

// newSku is a SKU to insert with the values that make it up, in axis order.
type newSku struct {
	id, code, barcode string
	price, compareAt  int64
	weight, order     int32
	values            []value
}

func jsonOf(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil { // maps of strings: cannot happen
		panic(err)
	}
	return b
}

// insertAxes writes the axes and values of a new product and one SKU per combination of values (one
// SKU with no axes), coded <prefix>-<pos>-<pos>.
func insertAxes(ctx context.Context, q *sqlcdb.Queries, pid string, p model.NewProduct) ([]newSku, error) {
	var vals sqlcdb.InsertOptionValuesParams
	axes := make([][]value, len(p.Options))
	for i, o := range p.Options {
		oid := newID()
		if err := q.InsertOption(ctx, sqlcdb.InsertOptionParams{ID: oid, ProductID: pid, Position: int32(i), Names: jsonOf(o.Names)}); err != nil { // #nosec G115 -- at most 3 axes
			return nil, err
		}
		for j, labels := range o.Values {
			v := value{id: newID(), optionID: oid, pos: j + 1, labels: labels}
			axes[i] = append(axes[i], v)
			vals.Ids, vals.OptionIds, vals.Positions, vals.Labels = append(vals.Ids, v.id), append(vals.OptionIds, oid), append(vals.Positions, int32(j)), append(vals.Labels, jsonOf(labels)) // #nosec G115 -- at most 20 values
		}
	}
	if len(vals.Ids) > 0 {
		if err := q.InsertOptionValues(ctx, vals); err != nil {
			return nil, err
		}
	}
	combos := [][]value{nil}
	for _, axis := range axes {
		var next [][]value
		for _, c := range combos {
			for _, v := range axis {
				next = append(next, append(slices.Clone(c), v))
			}
		}
		combos = next
	}
	skus := make([]newSku, len(combos))
	for i, c := range combos {
		code := []string{p.CodePrefix}
		for _, v := range c {
			code = append(code, strconv.Itoa(v.pos))
		}
		skus[i] = newSku{id: newID(), code: strings.Join(code, "-"), price: p.Price, weight: p.WeightGrams, order: int32(i), values: c} // #nosec G115 -- at most 100 SKUs
	}
	return skus, insertSkus(ctx, q, pid, skus)
}

// joinLabels is a SKU's variant label in one locale: its values' labels joined, only if every value has one.
func joinLabels(vals []value, l model.Locale) (string, bool) {
	parts := make([]string, len(vals))
	for i, v := range vals {
		t, ok := v.labels[l]
		if !ok {
			return "", false
		}
		parts[i] = t
	}
	return strings.Join(parts, " / "), len(vals) > 0
}

func insertSkus(ctx context.Context, q *sqlcdb.Queries, pid string, skus []newSku) error {
	p, l, v := sqlcdb.InsertSkusParams{ProductID: pid}, sqlcdb.InsertSkuLabelsParams{}, sqlcdb.InsertSkuValuesParams{}
	for _, s := range skus {
		p.Ids, p.Codes, p.Barcodes, p.Prices, p.CompareAts, p.Weights, p.Sorts = append(p.Ids, s.id), append(p.Codes, s.code), append(p.Barcodes, s.barcode),
			append(p.Prices, s.price), append(p.CompareAts, s.compareAt), append(p.Weights, s.weight), append(p.Sorts, s.order)
		for _, loc := range model.SupportedLocales() {
			if label, ok := joinLabels(s.values, loc); ok {
				l.SkuIds, l.Locales, l.Labels = append(l.SkuIds, s.id), append(l.Locales, string(loc)), append(l.Labels, label)
			}
		}
		for _, x := range s.values {
			v.SkuIds, v.OptionIds, v.ValueIds = append(v.SkuIds, s.id), append(v.OptionIds, x.optionID), append(v.ValueIds, x.id)
		}
	}
	if err := q.InsertSkus(ctx, p); err != nil {
		return err
	}
	if len(l.SkuIds) > 0 {
		if err := q.InsertSkuLabels(ctx, l); err != nil {
			return err
		}
	}
	if len(v.SkuIds) > 0 {
		return q.InsertSkuValues(ctx, v)
	}
	return nil
}

// resolveValues returns the values of ids in axis order, if they are exactly one value of each of the
// product's axes: a value of another product's axis is not found among the product's own.
func resolveValues(ctx context.Context, q *sqlcdb.Queries, pid string, ids []string) ([]value, error) {
	axes, err := q.CountOptions(ctx, pid)
	if err != nil {
		return nil, err
	}
	if int(axes) != len(ids) {
		return nil, bad("a SKU needs one value of each of the product's %d axes", axes)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := q.ListProductValues(ctx, sqlcdb.ListProductValuesParams{ProductID: pid, Ids: ids})
	if err != nil {
		return nil, err
	}
	out, seen := make([]value, len(rows)), map[string]bool{}
	for i, row := range rows {
		seen[row.OptionID] = true
		out[i] = value{id: row.ID, optionID: row.OptionID}
		if err := json.Unmarshal(row.Labels, &out[i].labels); err != nil {
			return nil, err
		}
	}
	if len(rows) != len(ids) || len(seen) != len(ids) {
		return nil, bad("the values are not one of each of the product's axes")
	}
	return out, nil
}

// AddOptionValue implements service.AdminRepository.
func (r *Admin) AddOptionValue(ctx context.Context, actor uuid.UUID, pid, optionID string, version int32, labels map[model.Locale]string) (model.AdminProduct, error) {
	return r.write(ctx, actor, pid, false, false, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		if _, err := bump(ctx, q, pid, version); err != nil {
			return err
		}
		next, err := q.NextValuePosition(ctx, sqlcdb.NextValuePositionParams{OptionID: optionID, ProductID: pid})
		if errors.Is(err, pgx.ErrNoRows) { // the axis is not this product's
			return model.ErrNotFound
		}
		if err != nil {
			return err
		}
		if next.N >= service.MaxAxisValues {
			return bad("an axis has at most %d values", service.MaxAxisValues)
		}
		vid := newID()
		if err := q.InsertOptionValues(ctx, sqlcdb.InsertOptionValuesParams{Ids: []string{vid}, OptionIds: []string{optionID}, Positions: []int32{next.Next}, Labels: [][]byte{jsonOf(labels)}}); err != nil {
			return err
		}
		return record(ctx, tx, actor, "option_value.create", "option_value", vid, nil, map[string]any{"product_id": pid, "option_id": optionID, "labels": labels})
	})
}

// AddSku implements service.AdminRepository.
func (r *Admin) AddSku(ctx context.Context, actor uuid.UUID, pid string, version int32, s model.NewSku) (model.AdminProduct, error) {
	return r.write(ctx, actor, pid, false, false, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		if _, err := bump(ctx, q, pid, version); err != nil {
			return err
		}
		vals, err := resolveValues(ctx, q, pid, s.ValueIDs)
		if err != nil {
			return err
		}
		n, err := q.CountSkusWithCombination(ctx, sqlcdb.CountSkusWithCombinationParams{ProductID: pid, ValueIds: slices.Sorted(slices.Values(append([]string{}, s.ValueIDs...)))})
		if err != nil {
			return err
		}
		if n > 0 {
			return model.ErrDuplicateCombination
		}
		order, err := q.NextSkuOrder(ctx, pid)
		if err != nil {
			return err
		}
		sku := newSku{id: newID(), code: s.Code, barcode: s.Barcode, price: s.Price, compareAt: s.CompareAt, weight: s.WeightGrams, order: order, values: vals}
		if err := insertSkus(ctx, q, pid, []newSku{sku}); err != nil {
			return err
		}
		if err := refreshListing(ctx, q, pid); err != nil {
			return err
		}
		return record(ctx, tx, actor, "sku.create", "sku", sku.id, nil, map[string]any{
			"product_id": pid, "sku_code": s.Code, "barcode": s.Barcode, "price": s.Price, "compare_at_price": s.CompareAt, "weight_grams": s.WeightGrams, "value_ids": s.ValueIDs,
		})
	})
}

// UpdateSku implements service.AdminRepository.
func (r *Admin) UpdateSku(ctx context.Context, actor uuid.UUID, pid, skuID string, version int32, p model.SkuPatch) (model.AdminProduct, error) {
	return r.write(ctx, actor, pid, false, false, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		prod, err := bump(ctx, q, pid, version)
		if err != nil {
			return err
		}
		old, err := lockSku(ctx, q, pid, skuID)
		if err != nil {
			return err
		}
		before, after := map[string]any{}, map[string]any{"product_id": pid}
		diff(before, after, "sku_code", old.SkuCode, p.Code)
		diff(before, after, "barcode", deref(old.Barcode), p.Barcode)
		diff(before, after, "compare_at_price", deref(old.CompareAtPrice), p.CompareAt)
		diff(before, after, "weight_grams", old.WeightGrams, p.WeightGrams)
		diff(before, after, "is_active", old.IsActive, p.Active)
		diff(before, after, "sort_order", old.SortOrder, p.SortOrder)
		_, activityChanged := after["is_active"]
		if activityChanged && *p.Active && old.IsBundle { // a combo goes back on sale only with every component on sale
			if n, err := q.CountUnsellableComponents(ctx, skuID); err != nil {
				return err
			} else if n > 0 {
				return bad("a component of the combo is not on sale")
			}
		}
		if activityChanged && !*p.Active {
			if n, err := q.CountActiveBundlesUsing(ctx, skuID); err != nil {
				return err
			} else if n > 0 {
				return model.ErrInUseByBundle
			}
		}
		if activityChanged && !*p.Active && model.ProductStatus(prod.Status) == model.ProductActive {
			st, err := q.ActivationState(ctx, pid)
			if err != nil {
				return err
			}
			if st.ActiveSkus <= 1 { // this one is the last: products_active_priced_check would otherwise rest on a stale price
				return model.ErrLastActiveSku
			}
		}
		if err := q.UpdateSku(ctx, sqlcdb.UpdateSkuParams{ID: skuID, SkuCode: p.Code, Barcode: p.Barcode, CompareAtPrice: p.CompareAt, WeightGrams: p.WeightGrams, IsActive: p.Active, SortOrder: p.SortOrder}); err != nil {
			return err
		}
		if activityChanged {
			if err := refreshListing(ctx, q, pid); err != nil {
				return err
			}
		}
		return record(ctx, tx, actor, "sku.update", "sku", skuID, before, after)
	})
}

// GetAdminProduct implements service.AdminRepository.
func (r *Admin) GetAdminProduct(ctx context.Context, pid string) (model.AdminProduct, error) {
	row, err := r.q.GetAdminProduct(ctx, pid)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.AdminProduct{}, model.ErrNotFound
	}
	if err != nil {
		return model.AdminProduct{}, fmt.Errorf("get admin product: %w", err)
	}
	p := model.AdminProduct{
		ID: row.ID, Version: row.Version, Status: model.ProductStatus(row.Status), BrandID: row.BrandID, CategoryID: row.CategoryID, Audience: row.Audience,
		AgeMin: int32(row.AgeMinMonths), AgeMax: int32(row.AgeMaxMonths), IsVietnamese: row.IsVietnamese, IsOrganic: row.IsOrganic, IsBpaFree: row.IsBpaFree,
		Restricted: row.PromotionRestricted, Attributes: row.Attributes, ListingPrice: deref(row.ListingPrice), Translations: map[model.Locale]model.AdminTranslation{},
	}
	trs, err := r.q.ListAdminTranslations(ctx, pid)
	if err != nil {
		return p, fmt.Errorf("list translations: %w", err)
	}
	for _, t := range trs {
		p.Translations[model.Locale(t.Locale)] = model.AdminTranslation{Name: t.Name, Slug: t.Slug, Description: t.Description}
	}
	opts, err := r.q.ListAdminOptions(ctx, pid)
	if err != nil {
		return p, fmt.Errorf("list options: %w", err)
	}
	for _, o := range opts {
		if n := len(p.Options); n == 0 || p.Options[n-1].ID != o.OptionID {
			ao := model.AdminOption{ID: o.OptionID, Position: int32(o.OptionPosition)}
			if err := json.Unmarshal(o.Names, &ao.Names); err != nil {
				return p, err
			}
			p.Options = append(p.Options, ao)
		}
		v := model.AdminValue{ID: o.ValueID, Position: int32(o.ValuePosition)}
		if err := json.Unmarshal(o.Labels, &v.Labels); err != nil {
			return p, err
		}
		last := &p.Options[len(p.Options)-1]
		last.Values = append(last.Values, v)
	}
	skus, err := r.q.ListAdminSkus(ctx, pid)
	if err != nil {
		return p, fmt.Errorf("list skus: %w", err)
	}
	for _, s := range skus {
		as := model.AdminSku{ID: s.ID, Code: s.SkuCode, Barcode: deref(s.Barcode), Price: s.Price, CompareAt: deref(s.CompareAtPrice), WeightGrams: s.WeightGrams,
			SortOrder: s.SortOrder, IsBundle: s.IsBundle, Active: s.IsActive, ValueIDs: s.ValueIds}
		if err := json.Unmarshal(s.Labels, &as.Labels); err != nil {
			return p, err
		}
		p.Skus = append(p.Skus, as)
	}
	comps, err := r.q.ListAdminComponents(ctx, pid)
	if err != nil {
		return p, fmt.Errorf("list components: %w", err)
	}
	for _, c := range comps {
		for i := range p.Skus {
			if p.Skus[i].ID == c.BundleSkuID {
				p.Skus[i].Components = append(p.Skus[i].Components, model.BundleComponent{SkuID: c.ComponentSkuID, Qty: c.Qty})
			}
		}
	}
	scheds, err := r.q.ListAdminSchedules(ctx, sqlcdb.ListAdminSchedulesParams{ProductID: pid, At: time.Now()})
	if err != nil {
		return p, fmt.Errorf("list schedules: %w", err)
	}
	for _, c := range scheds {
		p.Schedules = append(p.Schedules, model.AdminSchedule{ID: c.ID, SkuID: c.SkuID, Source: c.Source, Price: c.Price, Start: c.StartsAt, End: c.EndsAt})
	}
	hist, err := r.q.ListAdminSlugHistory(ctx, pid)
	if err != nil {
		return p, fmt.Errorf("list slug history: %w", err)
	}
	for _, h := range hist {
		p.SlugHistory = append(p.SlugHistory, model.LocalizedSlug{Locale: model.Locale(h.Locale), Slug: h.OldSlug})
	}
	return p, nil
}
