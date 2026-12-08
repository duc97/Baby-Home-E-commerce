# types

Shared TypeScript types (`Product`, `Category`, `Article`, `CartItem`, ...) — the contract components depend on. Components only ever depend on these shapes, never on where the data actually comes from (`services/gateway` through `lib/api/`; the article and account pages are still mock), so swapping a data source touches nothing here or in `components/`.

Once `packages/api-client` exists (generated from `services/gateway`'s GraphQL schema), types here should be re-exports of that, not hand-duplicated.
