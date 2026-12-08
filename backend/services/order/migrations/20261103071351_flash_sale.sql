-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."flash_sale_items" (
	"flash_sale_id" uuid NOT NULL,
	"sku_id" uuid NOT NULL,
	"sale_price" bigint NOT NULL,
	"quota" integer NOT NULL,
	"sold" integer DEFAULT 0 NOT NULL,
	"per_user_limit" integer DEFAULT 2 NOT NULL
);

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_items" ADD CONSTRAINT "flash_sale_items_per_user_limit_check" CHECK((per_user_limit > 0));

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_items" ADD CONSTRAINT "flash_sale_items_quota_check" CHECK((quota > 0));

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_items" ADD CONSTRAINT "flash_sale_items_sale_price_check" CHECK((sale_price > 0));

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_items" ADD CONSTRAINT "flash_sale_items_sold_check" CHECK((sold >= 0));

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_items" ADD CONSTRAINT "flash_sale_items_sold_within_quota_check" CHECK((sold <= quota));

/*
Statement 6
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY flash_sale_items_pkey ON public.flash_sale_items USING btree (flash_sale_id, sku_id);

/*
Statement 7
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_items" ADD CONSTRAINT "flash_sale_items_pkey" PRIMARY KEY USING INDEX "flash_sale_items_pkey";

/*
Statement 8
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."flash_sale_purchases" (
	"flash_sale_id" uuid NOT NULL,
	"sku_id" uuid NOT NULL,
	"user_id" uuid NOT NULL,
	"qty" integer NOT NULL
);

/*
Statement 9
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_purchases" ADD CONSTRAINT "flash_sale_purchases_qty_check" CHECK((qty > 0));

/*
Statement 10
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_purchases" ADD CONSTRAINT "flash_sale_purchases_flash_sale_id_sku_id_fkey" FOREIGN KEY (flash_sale_id, sku_id) REFERENCES flash_sale_items(flash_sale_id, sku_id) NOT VALID;

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_purchases" VALIDATE CONSTRAINT "flash_sale_purchases_flash_sale_id_sku_id_fkey";

/*
Statement 12
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY flash_sale_purchases_pkey ON public.flash_sale_purchases USING btree (flash_sale_id, sku_id, user_id);

/*
Statement 13
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_purchases" ADD CONSTRAINT "flash_sale_purchases_pkey" PRIMARY KEY USING INDEX "flash_sale_purchases_pkey";

/*
Statement 14
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."flash_sales" (
	"id" uuid NOT NULL,
	"starts_at" timestamp with time zone NOT NULL,
	"ends_at" timestamp with time zone NOT NULL,
	"name" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 15
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sales" ADD CONSTRAINT "flash_sales_period_check" CHECK((ends_at > starts_at));

/*
Statement 16
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY flash_sales_pkey ON public.flash_sales USING btree (id);

/*
Statement 17
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sales" ADD CONSTRAINT "flash_sales_pkey" PRIMARY KEY USING INDEX "flash_sales_pkey";

/*
Statement 18
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_items" ADD CONSTRAINT "flash_sale_items_flash_sale_id_fkey" FOREIGN KEY (flash_sale_id) REFERENCES flash_sales(id) NOT VALID;

/*
Statement 19
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_items" VALIDATE CONSTRAINT "flash_sale_items_flash_sale_id_fkey";

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_items" DROP CONSTRAINT "flash_sale_items_flash_sale_id_fkey";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."flash_sale_purchases" DROP CONSTRAINT "flash_sale_purchases_flash_sale_id_sku_id_fkey";

/*
Statement 2
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."flash_sale_items";

/*
Statement 3
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."flash_sale_purchases";

/*
Statement 4
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."flash_sales";
