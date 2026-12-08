-- +goose NO TRANSACTION
-- The diff tool also proposed dropping sku_price_schedules_sku_id_tstzrange_excl1 (it backs the hand-added EXCLUDE): left out, as in 20261106073742_reviews.sql.
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."pending_price_changes" (
	"id" uuid NOT NULL,
	"product_id" uuid NOT NULL,
	"sku_id" uuid NOT NULL,
	"requested_by" uuid NOT NULL,
	"decided_by" uuid,
	"price" bigint NOT NULL,
	"compare_at" bigint DEFAULT 0 NOT NULL,
	"requested_at" timestamp with time zone DEFAULT now() NOT NULL,
	"expires_at" timestamp with time zone DEFAULT (now() + '24:00:00'::interval) NOT NULL,
	"decided_at" timestamp with time zone,
	"version" integer NOT NULL,
	"status" text COLLATE "pg_catalog"."default" DEFAULT 'PENDING'::text NOT NULL
);

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" ADD CONSTRAINT "pending_price_changes_decided" CHECK(((status = 'PENDING'::text) = (decided_by IS NULL)));

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" ADD CONSTRAINT "pending_price_changes_distinct_people" CHECK(((decided_by IS NULL) OR (decided_by <> requested_by)));

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" ADD CONSTRAINT "pending_price_changes_price_check" CHECK((price > 0));

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" ADD CONSTRAINT "pending_price_changes_status_check" CHECK((status = ANY (ARRAY['PENDING'::text, 'EXECUTED'::text, 'REJECTED'::text])));

/*
Statement 5
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY pending_price_changes_pkey ON public.pending_price_changes USING btree (id);

/*
Statement 6
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" ADD CONSTRAINT "pending_price_changes_pkey" PRIMARY KEY USING INDEX "pending_price_changes_pkey";

/*
Statement 7
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY pending_price_changes_pending_idx ON public.pending_price_changes USING btree (requested_at) WHERE (status = 'PENDING'::text);

/*
Statement 8
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" ADD CONSTRAINT "pending_price_changes_product_id_fkey" FOREIGN KEY (product_id) REFERENCES products(id) NOT VALID;

/*
Statement 9
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" VALIDATE CONSTRAINT "pending_price_changes_product_id_fkey";

/*
Statement 10
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" ADD CONSTRAINT "pending_price_changes_sku_id_fkey" FOREIGN KEY (sku_id) REFERENCES skus(id) NOT VALID;

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" VALIDATE CONSTRAINT "pending_price_changes_sku_id_fkey";

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" DROP CONSTRAINT "pending_price_changes_product_id_fkey";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" DROP CONSTRAINT "pending_price_changes_sku_id_fkey";

/*
Statement 2
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."pending_price_changes";
