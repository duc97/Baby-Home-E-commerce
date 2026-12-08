# components

- `layout/` — site chrome shared across pages: header, footer, nav. Server Components unless a piece (e.g. the cart badge) genuinely needs client interactivity.
- `ui/` — small reusable primitives with no product/domain knowledge: `Button`, `Badge`, `Card`, `Price`, `PlaceholderImage`. If it doesn't know what a "product" is, it belongs here.
- `product/` — components that know about the product domain: `ProductCard`, `ProductGrid`, variant selectors, etc.

One component per file. Only extract a shared sub-component once something is reused in 2+ places — don't pre-split.
