-- +goose NO TRANSACTION
-- The diff tool also proposed dropping sku_price_schedules_sku_id_tstzrange_excl1: it backs the hand-added EXCLUDE
-- constraint (database-design.html), so it stays.
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."reviews" (
	"id" uuid NOT NULL,
	"product_id" uuid NOT NULL,
	"user_id" uuid,
	"order_id" uuid NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"published_at" timestamp with time zone,
	"rating" smallint NOT NULL,
	"display_name" text COLLATE "pg_catalog"."default" NOT NULL,
	"body" text COLLATE "pg_catalog"."default" DEFAULT ''::text NOT NULL,
	"status" text COLLATE "pg_catalog"."default" DEFAULT 'PENDING'::text NOT NULL
);

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."reviews" ADD CONSTRAINT "reviews_body_check" CHECK((length(body) <= 4000));

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."reviews" ADD CONSTRAINT "reviews_display_name_check" CHECK((length(display_name) <= 60));

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."reviews" ADD CONSTRAINT "reviews_rating_check" CHECK(((rating >= 1) AND (rating <= 5)));

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."reviews" ADD CONSTRAINT "reviews_status_check" CHECK((status = ANY (ARRAY['PENDING'::text, 'PUBLISHED'::text, 'REJECTED'::text])));

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."reviews" ADD CONSTRAINT "reviews_product_id_fkey" FOREIGN KEY (product_id) REFERENCES products(id) NOT VALID;

/*
Statement 6
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."reviews" VALIDATE CONSTRAINT "reviews_product_id_fkey";

/*
Statement 7
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY reviews_order_id_product_id_key ON public.reviews USING btree (order_id, product_id);

/*
Statement 8
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."reviews" ADD CONSTRAINT "reviews_order_id_product_id_key" UNIQUE USING INDEX "reviews_order_id_product_id_key";

/*
Statement 9
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY reviews_pkey ON public.reviews USING btree (id);

/*
Statement 10
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."reviews" ADD CONSTRAINT "reviews_pkey" PRIMARY KEY USING INDEX "reviews_pkey";

/*
Statement 11
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY reviews_pending_idx ON public.reviews USING btree (created_at) WHERE (status = 'PENDING'::text);

/*
Statement 12
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY reviews_product_published_idx ON public.reviews USING btree (product_id, published_at DESC, id DESC) WHERE (status = 'PUBLISHED'::text);

/*
Statement 13
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY reviews_user_idx ON public.reviews USING btree (user_id) WHERE (user_id IS NOT NULL);

-- +goose Down
/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."reviews" DROP CONSTRAINT "reviews_product_id_fkey";

/*
Statement 2
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."reviews";
