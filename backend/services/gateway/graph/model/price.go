package model

// SkuPrice is what catalog charges for one SKU now, in VND; CompareAt is 0 when there is no
// struck-through price. Not a GraphQL type: Sku.price and Sku.compareAtPrice read from it.
type SkuPrice struct {
	Price, CompareAt int64
}
