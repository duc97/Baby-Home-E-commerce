-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."pending_voucher_actions" (
	"id" uuid NOT NULL,
	"voucher_id" uuid NOT NULL,
	"requested_by" uuid NOT NULL,
	"decided_by" uuid,
	"requested_at" timestamp with time zone DEFAULT now() NOT NULL,
	"expires_at" timestamp with time zone DEFAULT (now() + '24:00:00'::interval) NOT NULL,
	"decided_at" timestamp with time zone,
	"action" text COLLATE "pg_catalog"."default" NOT NULL,
	"payload" jsonb NOT NULL,
	"status" text COLLATE "pg_catalog"."default" DEFAULT 'PENDING'::text NOT NULL
);

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_voucher_actions" ADD CONSTRAINT "pending_voucher_actions_action_check" CHECK((action = ANY (ARRAY['voucher.create'::text, 'voucher.usage_limit'::text])));

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_voucher_actions" ADD CONSTRAINT "pending_voucher_actions_decided" CHECK(((status = 'PENDING'::text) = (decided_by IS NULL)));

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_voucher_actions" ADD CONSTRAINT "pending_voucher_actions_distinct_people" CHECK(((decided_by IS NULL) OR (decided_by <> requested_by)));

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_voucher_actions" ADD CONSTRAINT "pending_voucher_actions_status_check" CHECK((status = ANY (ARRAY['PENDING'::text, 'EXECUTED'::text, 'REJECTED'::text])));

/*
Statement 5
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY pending_voucher_actions_pkey ON public.pending_voucher_actions USING btree (id);

/*
Statement 6
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_voucher_actions" ADD CONSTRAINT "pending_voucher_actions_pkey" PRIMARY KEY USING INDEX "pending_voucher_actions_pkey";

/*
Statement 7
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY pending_voucher_actions_pending_idx ON public.pending_voucher_actions USING btree (requested_at) WHERE (status = 'PENDING'::text);

-- +goose Down
/*
Statement 0
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."pending_voucher_actions";
