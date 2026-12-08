-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."admin_audit_log" (
	"id" uuid NOT NULL,
	"actor_user_id" uuid NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"action" text COLLATE "pg_catalog"."default" NOT NULL,
	"entity_type" text COLLATE "pg_catalog"."default" NOT NULL,
	"entity_id" text COLLATE "pg_catalog"."default" NOT NULL,
	"before" jsonb,
	"after" jsonb,
	"request_id" text COLLATE "pg_catalog"."default"
);

/*
Statement 1
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY admin_audit_log_pkey ON public.admin_audit_log USING btree (id);

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."admin_audit_log" ADD CONSTRAINT "admin_audit_log_pkey" PRIMARY KEY USING INDEX "admin_audit_log_pkey";

/*
Statement 3
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY admin_audit_log_actor_idx ON public.admin_audit_log USING btree (actor_user_id, created_at DESC);

/*
Statement 4
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY admin_audit_log_entity_idx ON public.admin_audit_log USING btree (entity_type, entity_id, created_at DESC);

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."failed_events" (
	"id" uuid NOT NULL,
	"event_id" uuid NOT NULL,
	"failed_at" timestamp with time zone DEFAULT now() NOT NULL,
	"resolved_at" timestamp with time zone,
	"attempts" integer NOT NULL,
	"consumer" text COLLATE "pg_catalog"."default" NOT NULL,
	"event_type" text COLLATE "pg_catalog"."default" NOT NULL,
	"payload" bytea NOT NULL,
	"last_error" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 6
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY failed_events_consumer_event_id_key ON public.failed_events USING btree (consumer, event_id);

/*
Statement 7
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."failed_events" ADD CONSTRAINT "failed_events_consumer_event_id_key" UNIQUE USING INDEX "failed_events_consumer_event_id_key";

/*
Statement 8
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY failed_events_pkey ON public.failed_events USING btree (id);

/*
Statement 9
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."failed_events" ADD CONSTRAINT "failed_events_pkey" PRIMARY KEY USING INDEX "failed_events_pkey";

/*
Statement 10
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY failed_events_open_idx ON public.failed_events USING btree (failed_at) WHERE (resolved_at IS NULL);

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."outbox" (
	"id" uuid NOT NULL,
	"aggregate_id" uuid NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"sent_at" timestamp with time zone,
	"aggregate_type" text COLLATE "pg_catalog"."default" NOT NULL,
	"event_type" text COLLATE "pg_catalog"."default" NOT NULL,
	"payload" bytea NOT NULL,
	"headers" jsonb DEFAULT '{}'::jsonb NOT NULL
);

/*
Statement 12
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY outbox_pkey ON public.outbox USING btree (id);

/*
Statement 13
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."outbox" ADD CONSTRAINT "outbox_pkey" PRIMARY KEY USING INDEX "outbox_pkey";

/*
Statement 14
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY outbox_sent_idx ON public.outbox USING btree (sent_at) WHERE (sent_at IS NOT NULL);

/*
Statement 15
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY outbox_unsent_idx ON public.outbox USING btree (id) WHERE (sent_at IS NULL);

/*
Statement 16
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."payments" (
	"id" uuid NOT NULL,
	"order_id" uuid NOT NULL,
	"expires_at" timestamp with time zone,
	"amount" bigint NOT NULL,
	"refunded_total" bigint DEFAULT 0 NOT NULL,
	"succeeded_at" timestamp with time zone,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"version" integer DEFAULT 0 NOT NULL,
	"attempt_no" smallint DEFAULT 1 NOT NULL,
	"method" text COLLATE "pg_catalog"."default" NOT NULL,
	"status" text COLLATE "pg_catalog"."default" NOT NULL,
	"provider_txn_ref" text COLLATE "pg_catalog"."default",
	"provider_transaction_no" text COLLATE "pg_catalog"."default"
);

/*
Statement 17
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."payments" ADD CONSTRAINT "payments_amount_check" CHECK((amount > 0));

/*
Statement 18
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."payments" ADD CONSTRAINT "payments_method_check" CHECK((method = ANY (ARRAY['COD'::text, 'VNPAY'::text, 'MOMO'::text, 'ZALOPAY'::text])));

/*
Statement 19
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."payments" ADD CONSTRAINT "payments_refund_check" CHECK((refunded_total <= amount));

/*
Statement 20
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."payments" ADD CONSTRAINT "payments_refunded_total_check" CHECK((refunded_total >= 0));

/*
Statement 21
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."payments" ADD CONSTRAINT "payments_status_check" CHECK((status = ANY (ARRAY['PENDING'::text, 'SUCCEEDED'::text, 'SUCCEEDED_ORPHAN'::text, 'FAILED'::text, 'EXPIRED'::text, 'PENDING_COD'::text, 'COD_COLLECTED'::text, 'COD_FAILED'::text])));

/*
Statement 22
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY payments_method_provider_txn_ref_key ON public.payments USING btree (method, provider_txn_ref);

/*
Statement 23
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."payments" ADD CONSTRAINT "payments_method_provider_txn_ref_key" UNIQUE USING INDEX "payments_method_provider_txn_ref_key";

/*
Statement 24
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY payments_order_id_attempt_no_key ON public.payments USING btree (order_id, attempt_no);

/*
Statement 25
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."payments" ADD CONSTRAINT "payments_order_id_attempt_no_key" UNIQUE USING INDEX "payments_order_id_attempt_no_key";

/*
Statement 26
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY payments_pkey ON public.payments USING btree (id);

/*
Statement 27
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."payments" ADD CONSTRAINT "payments_pkey" PRIMARY KEY USING INDEX "payments_pkey";

/*
Statement 28
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY payments_one_accounted_per_order_key ON public.payments USING btree (order_id) WHERE (status = ANY (ARRAY['SUCCEEDED'::text, 'COD_COLLECTED'::text]));

/*
Statement 29
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY payments_one_open_per_order_key ON public.payments USING btree (order_id) WHERE (status = ANY (ARRAY['PENDING'::text, 'PENDING_COD'::text]));

/*
Statement 30
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY payments_orphan_idx ON public.payments USING btree (created_at) WHERE ((status = 'SUCCEEDED_ORPHAN'::text) AND (refunded_total < amount));

/*
Statement 31
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY payments_pending_expiry_idx ON public.payments USING btree (expires_at) WHERE (status = 'PENDING'::text);

/*
Statement 32
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."processed_events" (
	"event_id" uuid NOT NULL,
	"processed_at" timestamp with time zone DEFAULT now() NOT NULL,
	"consumer" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 33
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY processed_events_pkey ON public.processed_events USING btree (consumer, event_id);

/*
Statement 34
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."processed_events" ADD CONSTRAINT "processed_events_pkey" PRIMARY KEY USING INDEX "processed_events_pkey";

/*
Statement 35
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY processed_events_processed_at_idx ON public.processed_events USING btree (processed_at);

/*
Statement 36
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."refunds" (
	"id" uuid NOT NULL,
	"payment_id" uuid NOT NULL,
	"idempotency_key" uuid NOT NULL,
	"amount" bigint NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"completed_at" timestamp with time zone,
	"status" text COLLATE "pg_catalog"."default" NOT NULL,
	"reason" text COLLATE "pg_catalog"."default" NOT NULL,
	"provider_refund_ref" text COLLATE "pg_catalog"."default"
);

/*
Statement 37
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refunds" ADD CONSTRAINT "refunds_amount_check" CHECK((amount > 0));

/*
Statement 38
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refunds" ADD CONSTRAINT "refunds_reason_check" CHECK((reason = ANY (ARRAY['ORDER_CANCELLED'::text, 'OUT_OF_STOCK_AFTER_PAYMENT'::text, 'ORPHAN_PAYMENT'::text, 'RETURN'::text, 'GOODWILL'::text])));

/*
Statement 39
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refunds" ADD CONSTRAINT "refunds_status_check" CHECK((status = ANY (ARRAY['PENDING'::text, 'SUCCEEDED'::text, 'FAILED'::text])));

/*
Statement 40
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refunds" ADD CONSTRAINT "refunds_payment_id_fkey" FOREIGN KEY (payment_id) REFERENCES payments(id) NOT VALID;

/*
Statement 41
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refunds" VALIDATE CONSTRAINT "refunds_payment_id_fkey";

/*
Statement 42
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY refunds_idempotency_key_key ON public.refunds USING btree (idempotency_key);

/*
Statement 43
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refunds" ADD CONSTRAINT "refunds_idempotency_key_key" UNIQUE USING INDEX "refunds_idempotency_key_key";

/*
Statement 44
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY refunds_pkey ON public.refunds USING btree (id);

/*
Statement 45
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refunds" ADD CONSTRAINT "refunds_pkey" PRIMARY KEY USING INDEX "refunds_pkey";

/*
Statement 46
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY refunds_payment_idx ON public.refunds USING btree (payment_id);

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refunds" DROP CONSTRAINT "refunds_payment_id_fkey";

/*
Statement 1
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."admin_audit_log";

/*
Statement 2
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."failed_events";

/*
Statement 3
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."outbox";

/*
Statement 4
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."payments";

/*
Statement 5
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."processed_events";

/*
Statement 6
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."refunds";
