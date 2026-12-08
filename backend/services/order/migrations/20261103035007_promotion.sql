-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."gift_rules" (
	"id" uuid NOT NULL,
	"trigger_sku_id" uuid,
	"gift_sku_id" uuid NOT NULL,
	"min_order_total" bigint,
	"starts_at" timestamp with time zone NOT NULL,
	"ends_at" timestamp with time zone NOT NULL,
	"gift_qty" integer NOT NULL,
	"name" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."gift_rules" ADD CONSTRAINT "gift_rules_gift_qty_check" CHECK((gift_qty > 0));

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."gift_rules" ADD CONSTRAINT "gift_rules_min_order_total_check" CHECK((min_order_total > 0));

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."gift_rules" ADD CONSTRAINT "gift_rules_period_check" CHECK((ends_at > starts_at));

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."gift_rules" ADD CONSTRAINT "gift_rules_trigger_check" CHECK(((trigger_sku_id IS NULL) <> (min_order_total IS NULL)));

/*
Statement 5
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY gift_rules_pkey ON public.gift_rules USING btree (id);

/*
Statement 6
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."gift_rules" ADD CONSTRAINT "gift_rules_pkey" PRIMARY KEY USING INDEX "gift_rules_pkey";

/*
Statement 7
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."voucher_assignments" (
	"voucher_id" uuid NOT NULL,
	"user_id" uuid NOT NULL,
	"assigned_at" timestamp with time zone DEFAULT now() NOT NULL
);

/*
Statement 8
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY voucher_assignments_pkey ON public.voucher_assignments USING btree (voucher_id, user_id);

/*
Statement 9
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_assignments" ADD CONSTRAINT "voucher_assignments_pkey" PRIMARY KEY USING INDEX "voucher_assignments_pkey";

/*
Statement 10
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY voucher_assignments_user_idx ON public.voucher_assignments USING btree (user_id);

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."voucher_redemptions" (
	"voucher_id" uuid NOT NULL,
	"order_id" uuid NOT NULL,
	"user_id" uuid,
	"discount_amount" bigint NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"status" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 12
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_redemptions" ADD CONSTRAINT "voucher_redemptions_discount_amount_check" CHECK((discount_amount >= 0));

/*
Statement 13
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_redemptions" ADD CONSTRAINT "voucher_redemptions_status_check" CHECK((status = ANY (ARRAY['APPLIED'::text, 'REVERSED'::text])));

/*
Statement 14
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_redemptions" ADD CONSTRAINT "voucher_redemptions_order_id_fkey" FOREIGN KEY (order_id) REFERENCES orders(id) NOT VALID;

/*
Statement 15
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_redemptions" VALIDATE CONSTRAINT "voucher_redemptions_order_id_fkey";

/*
Statement 16
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY voucher_redemptions_pkey ON public.voucher_redemptions USING btree (voucher_id, order_id);

/*
Statement 17
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_redemptions" ADD CONSTRAINT "voucher_redemptions_pkey" PRIMARY KEY USING INDEX "voucher_redemptions_pkey";

/*
Statement 18
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY voucher_redemptions_order_idx ON public.voucher_redemptions USING btree (order_id);

/*
Statement 19
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."voucher_user_usage" (
	"voucher_id" uuid NOT NULL,
	"user_id" uuid NOT NULL,
	"used" integer NOT NULL
);

/*
Statement 20
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_user_usage" ADD CONSTRAINT "voucher_user_usage_used_check" CHECK((used >= 0));

/*
Statement 21
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY voucher_user_usage_pkey ON public.voucher_user_usage USING btree (voucher_id, user_id);

/*
Statement 22
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_user_usage" ADD CONSTRAINT "voucher_user_usage_pkey" PRIMARY KEY USING INDEX "voucher_user_usage_pkey";

/*
Statement 23
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."vouchers" (
	"id" uuid NOT NULL,
	"starts_at" timestamp with time zone NOT NULL,
	"value" bigint NOT NULL,
	"max_discount" bigint,
	"min_order_total" bigint DEFAULT 0 NOT NULL,
	"ends_at" timestamp with time zone NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"usage_limit" integer,
	"per_user_limit" integer DEFAULT 1 NOT NULL,
	"used_count" integer DEFAULT 0 NOT NULL,
	"is_public" boolean DEFAULT true NOT NULL,
	"kind" text COLLATE "pg_catalog"."default" NOT NULL,
	"code" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 24
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_code_upper_check" CHECK((code = upper(code)));

/*
Statement 25
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_kind_check" CHECK((kind = ANY (ARRAY['FIXED'::text, 'PERCENT'::text, 'FREE_SHIPPING'::text])));

/*
Statement 26
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_max_discount_check" CHECK((max_discount > 0));

/*
Statement 27
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_max_discount_kind_check" CHECK(((kind = 'PERCENT'::text) OR (max_discount IS NULL)));

/*
Statement 28
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_min_order_total_check" CHECK((min_order_total >= 0));

/*
Statement 29
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_per_user_limit_check" CHECK((per_user_limit > 0));

/*
Statement 30
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_percent_check" CHECK(((kind <> 'PERCENT'::text) OR ((value >= 1) AND (value <= 10000) AND (max_discount IS NOT NULL))));

/*
Statement 31
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_period_check" CHECK((ends_at > starts_at));

/*
Statement 32
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_usage_check" CHECK(((usage_limit IS NULL) OR (used_count <= usage_limit)));

/*
Statement 33
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_usage_limit_check" CHECK((usage_limit > 0));

/*
Statement 34
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_used_count_check" CHECK((used_count >= 0));

/*
Statement 35
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_value_check" CHECK((value >= 0));

/*
Statement 36
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY vouchers_code_key ON public.vouchers USING btree (code);

/*
Statement 37
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_code_key" UNIQUE USING INDEX "vouchers_code_key";

/*
Statement 38
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY vouchers_pkey ON public.vouchers USING btree (id);

/*
Statement 39
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."vouchers" ADD CONSTRAINT "vouchers_pkey" PRIMARY KEY USING INDEX "vouchers_pkey";

/*
Statement 40
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_assignments" ADD CONSTRAINT "voucher_assignments_voucher_id_fkey" FOREIGN KEY (voucher_id) REFERENCES vouchers(id) NOT VALID;

/*
Statement 41
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_assignments" VALIDATE CONSTRAINT "voucher_assignments_voucher_id_fkey";

/*
Statement 42
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_redemptions" ADD CONSTRAINT "voucher_redemptions_voucher_id_fkey" FOREIGN KEY (voucher_id) REFERENCES vouchers(id) NOT VALID;

/*
Statement 43
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_redemptions" VALIDATE CONSTRAINT "voucher_redemptions_voucher_id_fkey";

/*
Statement 44
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_user_usage" ADD CONSTRAINT "voucher_user_usage_voucher_id_fkey" FOREIGN KEY (voucher_id) REFERENCES vouchers(id) NOT VALID;

/*
Statement 45
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_user_usage" VALIDATE CONSTRAINT "voucher_user_usage_voucher_id_fkey";

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_assignments" DROP CONSTRAINT "voucher_assignments_voucher_id_fkey";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_redemptions" DROP CONSTRAINT "voucher_redemptions_order_id_fkey";

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_redemptions" DROP CONSTRAINT "voucher_redemptions_voucher_id_fkey";

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."voucher_user_usage" DROP CONSTRAINT "voucher_user_usage_voucher_id_fkey";

/*
Statement 4
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."gift_rules";

/*
Statement 5
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."voucher_assignments";

/*
Statement 6
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."voucher_redemptions";

/*
Statement 7
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."voucher_user_usage";

/*
Statement 8
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."vouchers";
