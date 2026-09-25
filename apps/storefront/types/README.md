# types

Shared TypeScript types (`Product`, `Category`, `Article`, `CartItem`, ...) — the contract components depend on. Components only ever depend on these shapes, never on where the data actually comes from (`lib/mock/*` today, `services/gateway` later), so swapping the data source in Giai đoạn 3 touches nothing here or in `components/`.

Once `packages/api-client` exists (generated from `services/gateway`'s GraphQL schema), types here should be re-exports of that, not hand-duplicated.
