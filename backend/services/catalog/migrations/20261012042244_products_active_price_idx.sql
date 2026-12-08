-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
  - INDEX_BUILD: This might affect database performance. Concurrent index builds require a non-trivial amount of CPU, potentially affecting database performance. They also can take a while but do not lock out writes.
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
-- A CONCURRENTLY build aborted by lock_timeout leaves an INVALID index that makes the retry fail
-- with "already exists" (goose does not record a NO TRANSACTION migration that failed).
DROP INDEX CONCURRENTLY IF EXISTS "public"."products_active_price_idx";
CREATE INDEX CONCURRENTLY products_active_price_idx ON public.products USING btree (listing_price, id) WHERE (status = 'ACTIVE'::text);

-- +goose Down
/*
Statement 0
  - INDEX_DROPPED: Dropping this index means queries that use this index might perform worse because they will no longer will be able to leverage it.
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP INDEX CONCURRENTLY IF EXISTS "public"."products_active_price_idx";
