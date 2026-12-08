-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."loyalty_accounts" (
	"user_id" uuid NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"balance" integer DEFAULT 0 NOT NULL,
	"version" integer DEFAULT 0 NOT NULL,
	"tier" text COLLATE "pg_catalog"."default" DEFAULT 'MEMBER'::text NOT NULL
);

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_accounts" ADD CONSTRAINT "loyalty_accounts_balance_check" CHECK((balance >= 0));

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_accounts" ADD CONSTRAINT "loyalty_accounts_tier_check" CHECK((tier = ANY (ARRAY['MEMBER'::text, 'SILVER'::text, 'GOLD'::text])));

/*
Statement 3
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY loyalty_accounts_pkey ON public.loyalty_accounts USING btree (user_id);

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_accounts" ADD CONSTRAINT "loyalty_accounts_pkey" PRIMARY KEY USING INDEX "loyalty_accounts_pkey";

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."loyalty_ledger" (
	"id" uuid NOT NULL,
	"user_id" uuid NOT NULL,
	"order_id" uuid,
	"lot_id" uuid,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"delta" integer NOT NULL,
	"reason" text COLLATE "pg_catalog"."default" NOT NULL,
	"note" text COLLATE "pg_catalog"."default"
);

/*
Statement 6
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_ledger" ADD CONSTRAINT "loyalty_ledger_delta_check" CHECK((delta <> 0));

/*
Statement 7
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_ledger" ADD CONSTRAINT "loyalty_ledger_reason_check" CHECK((reason = ANY (ARRAY['EARN_ORDER'::text, 'REDEEM_ORDER'::text, 'REVERSE_EARN'::text, 'REVERSE_REDEEM'::text, 'EXPIRE'::text, 'ADJUST'::text])));

/*
Statement 8
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_ledger" ADD CONSTRAINT "loyalty_ledger_user_id_fkey" FOREIGN KEY (user_id) REFERENCES loyalty_accounts(user_id) NOT VALID;

/*
Statement 9
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_ledger" VALIDATE CONSTRAINT "loyalty_ledger_user_id_fkey";

/*
Statement 10
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY loyalty_ledger_pkey ON public.loyalty_ledger USING btree (id);

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_ledger" ADD CONSTRAINT "loyalty_ledger_pkey" PRIMARY KEY USING INDEX "loyalty_ledger_pkey";

/*
Statement 12
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY loyalty_ledger_lot_once_idx ON public.loyalty_ledger USING btree (order_id, reason, lot_id) WHERE (reason = ANY (ARRAY['REDEEM_ORDER'::text, 'REVERSE_REDEEM'::text]));

/*
Statement 13
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY loyalty_ledger_once_idx ON public.loyalty_ledger USING btree (order_id, reason) WHERE (reason = ANY (ARRAY['EARN_ORDER'::text, 'REVERSE_EARN'::text]));

/*
Statement 14
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY loyalty_ledger_user_idx ON public.loyalty_ledger USING btree (user_id, created_at DESC);

/*
Statement 15
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."loyalty_lots" (
	"id" uuid NOT NULL,
	"user_id" uuid NOT NULL,
	"order_id" uuid,
	"expires_at" timestamp with time zone NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"points_earned" integer NOT NULL,
	"points_remaining" integer NOT NULL
);

/*
Statement 16
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_lots" ADD CONSTRAINT "loyalty_lots_points_earned_check" CHECK((points_earned > 0));

/*
Statement 17
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_lots" ADD CONSTRAINT "loyalty_lots_points_remaining_check" CHECK((points_remaining >= 0));

/*
Statement 18
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_lots" ADD CONSTRAINT "loyalty_lots_remaining_check" CHECK((points_remaining <= points_earned));

/*
Statement 19
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_lots" ADD CONSTRAINT "loyalty_lots_user_id_fkey" FOREIGN KEY (user_id) REFERENCES loyalty_accounts(user_id) NOT VALID;

/*
Statement 20
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_lots" VALIDATE CONSTRAINT "loyalty_lots_user_id_fkey";

/*
Statement 21
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY loyalty_lots_order_id_key ON public.loyalty_lots USING btree (order_id);

/*
Statement 22
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_lots" ADD CONSTRAINT "loyalty_lots_order_id_key" UNIQUE USING INDEX "loyalty_lots_order_id_key";

/*
Statement 23
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY loyalty_lots_pkey ON public.loyalty_lots USING btree (id);

/*
Statement 24
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_lots" ADD CONSTRAINT "loyalty_lots_pkey" PRIMARY KEY USING INDEX "loyalty_lots_pkey";

/*
Statement 25
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY loyalty_lots_expiry_idx ON public.loyalty_lots USING btree (expires_at) WHERE (points_remaining > 0);

/*
Statement 26
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY loyalty_lots_spend_idx ON public.loyalty_lots USING btree (user_id, expires_at) WHERE (points_remaining > 0);

/*
Statement 27
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_ledger" ADD CONSTRAINT "loyalty_ledger_lot_id_fkey" FOREIGN KEY (lot_id) REFERENCES loyalty_lots(id) NOT VALID;

/*
Statement 28
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_ledger" VALIDATE CONSTRAINT "loyalty_ledger_lot_id_fkey";

/*
Statement 29
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_ledger" ADD CONSTRAINT "loyalty_ledger_order_id_fkey" FOREIGN KEY (order_id) REFERENCES orders(id) NOT VALID;

/*
Statement 30
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_ledger" VALIDATE CONSTRAINT "loyalty_ledger_order_id_fkey";

/*
Statement 31
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_lots" ADD CONSTRAINT "loyalty_lots_order_id_fkey" FOREIGN KEY (order_id) REFERENCES orders(id) NOT VALID;

/*
Statement 32
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_lots" VALIDATE CONSTRAINT "loyalty_lots_order_id_fkey";

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_ledger" DROP CONSTRAINT "loyalty_ledger_lot_id_fkey";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_ledger" DROP CONSTRAINT "loyalty_ledger_order_id_fkey";

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_ledger" DROP CONSTRAINT "loyalty_ledger_user_id_fkey";

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_lots" DROP CONSTRAINT "loyalty_lots_order_id_fkey";

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."loyalty_lots" DROP CONSTRAINT "loyalty_lots_user_id_fkey";

/*
Statement 5
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."loyalty_accounts";

/*
Statement 6
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."loyalty_ledger";

/*
Statement 7
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."loyalty_lots";
