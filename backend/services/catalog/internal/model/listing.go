package model

// JobRun is the outcome of one run of a listing job (B2.10a).
type JobRun struct {
	Skipped  bool // another instance held the job's lock: nothing was done
	Rows     int  // rows written (listing_price changed / product_stats changed)
	Unpriced int  // ACTIVE products with no active SKU, left with their old listing_price
}
