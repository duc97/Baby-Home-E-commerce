-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."flash_sale_tombstones" (
	"source_ref" uuid NOT NULL,
	"ended_at" timestamp with time zone DEFAULT now() NOT NULL
);

/*
Statement 1
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY flash_sale_tombstones_pkey ON public.flash_sale_tombstones USING btree (source_ref);

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_tombstones" ADD CONSTRAINT "flash_sale_tombstones_pkey" PRIMARY KEY USING INDEX "flash_sale_tombstones_pkey";

-- +goose Down
/*
Statement 0
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."flash_sale_tombstones";
