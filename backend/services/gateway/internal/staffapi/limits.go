package staffapi

// Body limits of the staff routes; a route with a bigger body (a product, an article, a COD statement) names its own.
const (
	maxAdminBody = 64 << 10
	maxEmptyBody = 64 // `{}` and some room
)
