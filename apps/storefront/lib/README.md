# lib

Non-component code: data access, formatting helpers, small utilities.

- `mock/` (Giai đoạn 1) — hardcoded data matching the real `types/` shapes, standing in for `services/gateway` until it exists. Deleted incrementally in Giai đoạn 3 as each piece is replaced by a real fetch.

Nothing here should import from `components/`.
