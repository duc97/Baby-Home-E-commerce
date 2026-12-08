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
CREATE TABLE "public"."idempotency_keys" (
	"user_id" uuid NOT NULL,
	"order_id" uuid NOT NULL,
	"locked_until" timestamp with time zone NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"lock_version" integer DEFAULT 0 NOT NULL,
	"key" text COLLATE "pg_catalog"."default" NOT NULL,
	"request_hash" bytea NOT NULL,
	"status" text COLLATE "pg_catalog"."default" NOT NULL,
	"response" jsonb
);

/*
Statement 12
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."idempotency_keys" ADD CONSTRAINT "idempotency_keys_key_check" CHECK(((length(key) >= 16) AND (length(key) <= 64)));

/*
Statement 13
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."idempotency_keys" ADD CONSTRAINT "idempotency_keys_status_check" CHECK((status = ANY (ARRAY['IN_PROGRESS'::text, 'COMPLETED'::text])));

/*
Statement 14
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY idempotency_keys_pkey ON public.idempotency_keys USING btree (user_id, key);

/*
Statement 15
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."idempotency_keys" ADD CONSTRAINT "idempotency_keys_pkey" PRIMARY KEY USING INDEX "idempotency_keys_pkey";

/*
Statement 16
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY idempotency_keys_created_idx ON public.idempotency_keys USING btree (created_at);

/*
Statement 17
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."order_items" (
	"flash_sale_id" uuid,
	"sku_id" uuid NOT NULL,
	"product_id" uuid NOT NULL,
	"order_id" uuid NOT NULL,
	"line_promo_discount" bigint DEFAULT 0 NOT NULL,
	"line_total" bigint NOT NULL,
	"line_points_discount" bigint DEFAULT 0 NOT NULL,
	"line_voucher_discount" bigint DEFAULT 0 NOT NULL,
	"unit_price" bigint NOT NULL,
	"qty" integer NOT NULL,
	"line_no" smallint NOT NULL,
	"is_gift" boolean DEFAULT false NOT NULL,
	"promotion_restricted" boolean NOT NULL,
	"sku_code" text COLLATE "pg_catalog"."default" NOT NULL,
	"variant_label" text COLLATE "pg_catalog"."default" DEFAULT ''::text NOT NULL,
	"product_name" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 18
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_items" ADD CONSTRAINT "order_items_gift_price_check" CHECK((is_gift = (unit_price = 0)));

/*
Statement 19
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_items" ADD CONSTRAINT "order_items_line_points_discount_check" CHECK((line_points_discount >= 0));

/*
Statement 20
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_items" ADD CONSTRAINT "order_items_line_promo_discount_check" CHECK((line_promo_discount >= 0));

/*
Statement 21
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_items" ADD CONSTRAINT "order_items_line_total_check" CHECK(((line_total = ((((unit_price * qty) - line_promo_discount) - line_voucher_discount) - line_points_discount)) AND (line_total >= 0)));

/*
Statement 22
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_items" ADD CONSTRAINT "order_items_line_voucher_discount_check" CHECK((line_voucher_discount >= 0));

/*
Statement 23
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_items" ADD CONSTRAINT "order_items_qty_check" CHECK((qty > 0));

/*
Statement 24
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_items" ADD CONSTRAINT "order_items_restricted_check" CHECK(((NOT promotion_restricted) OR ((line_promo_discount = 0) AND (line_voucher_discount = 0) AND (line_points_discount = 0) AND (NOT is_gift) AND (flash_sale_id IS NULL))));

/*
Statement 25
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_items" ADD CONSTRAINT "order_items_unit_price_check" CHECK((unit_price >= 0));

/*
Statement 26
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY order_items_pkey ON public.order_items USING btree (order_id, line_no);

/*
Statement 27
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_items" ADD CONSTRAINT "order_items_pkey" PRIMARY KEY USING INDEX "order_items_pkey";

/*
Statement 28
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."order_status_history" (
	"id" uuid NOT NULL,
	"order_id" uuid NOT NULL,
	"event_id" uuid,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"from_status" text COLLATE "pg_catalog"."default",
	"to_status" text COLLATE "pg_catalog"."default" NOT NULL,
	"actor" text COLLATE "pg_catalog"."default" NOT NULL,
	"reason" text COLLATE "pg_catalog"."default"
);

/*
Statement 29
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY order_status_history_pkey ON public.order_status_history USING btree (id);

/*
Statement 30
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_status_history" ADD CONSTRAINT "order_status_history_pkey" PRIMARY KEY USING INDEX "order_status_history_pkey";

/*
Statement 31
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY order_status_history_order_idx ON public.order_status_history USING btree (order_id, created_at);

/*
Statement 32
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."orders" (
	"user_id" uuid,
	"id" uuid NOT NULL,
	"placed_at" timestamp with time zone DEFAULT now() NOT NULL,
	"cancelled_at" timestamp with time zone,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"subtotal" bigint NOT NULL,
	"promo_discount" bigint DEFAULT 0 NOT NULL,
	"voucher_discount" bigint DEFAULT 0 NOT NULL,
	"points_discount" bigint DEFAULT 0 NOT NULL,
	"shipping_fee" bigint DEFAULT 0 NOT NULL,
	"shipping_discount" bigint DEFAULT 0 NOT NULL,
	"total" bigint NOT NULL,
	"delivered_at" timestamp with time zone,
	"confirmed_at" timestamp with time zone,
	"anonymized_at" timestamp with time zone,
	"version" integer DEFAULT 0 NOT NULL,
	"status" text COLLATE "pg_catalog"."default" NOT NULL,
	"ship_address_text" text COLLATE "pg_catalog"."default",
	"ship_street_line" text COLLATE "pg_catalog"."default",
	"customer_note" text COLLATE "pg_catalog"."default",
	"ship_phone_e164" text COLLATE "pg_catalog"."default",
	"locale" text COLLATE "pg_catalog"."default" NOT NULL,
	"ship_province_code" text COLLATE "pg_catalog"."default",
	"ship_recipient_name" text COLLATE "pg_catalog"."default",
	"ship_ward_code" text COLLATE "pg_catalog"."default",
	"cancel_reason" text COLLATE "pg_catalog"."default",
	"order_number" text COLLATE "pg_catalog"."default" NOT NULL,
	"payment_method" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 33
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_amounts_check" CHECK((total = (((((subtotal - promo_discount) - voucher_discount) - points_discount) + shipping_fee) - shipping_discount)));

/*
Statement 34
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_cancel_reason_check" CHECK((length(cancel_reason) <= 500));

/*
Statement 35
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_customer_note_check" CHECK((length(customer_note) <= 500));

/*
Statement 36
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_locale_check" CHECK((locale = ANY (ARRAY['vi'::text, 'en'::text])));

/*
Statement 37
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_payment_method_check" CHECK((payment_method = ANY (ARRAY['COD'::text, 'VNPAY'::text, 'MOMO'::text, 'ZALOPAY'::text, 'ZERO_TOTAL'::text])));

/*
Statement 38
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_points_discount_check" CHECK((points_discount >= 0));

/*
Statement 39
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_promo_discount_check" CHECK((promo_discount >= 0));

/*
Statement 40
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_ship_info_check" CHECK(((anonymized_at IS NOT NULL) OR ((ship_recipient_name IS NOT NULL) AND (ship_phone_e164 IS NOT NULL) AND (ship_province_code IS NOT NULL) AND (ship_ward_code IS NOT NULL) AND (ship_street_line IS NOT NULL) AND (ship_address_text IS NOT NULL))));

/*
Statement 41
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_ship_recipient_name_check" CHECK((length(ship_recipient_name) <= 100));

/*
Statement 42
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_ship_street_line_check" CHECK((length(ship_street_line) <= 200));

/*
Statement 43
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_shipping_discount_cap_check" CHECK((shipping_discount <= shipping_fee));

/*
Statement 44
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_shipping_discount_check" CHECK((shipping_discount >= 0));

/*
Statement 45
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_shipping_fee_check" CHECK((shipping_fee >= 0));

/*
Statement 46
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_status_check" CHECK((status = ANY (ARRAY['PENDING_PAYMENT'::text, 'CONFIRMED'::text, 'SHIPPED'::text, 'DELIVERED'::text, 'DELIVERY_FAILED'::text, 'RETURNING_TO_SENDER'::text, 'RETURN_REQUESTED'::text, 'RETURNED'::text, 'CANCELLED'::text])));

/*
Statement 47
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_subtotal_check" CHECK((subtotal > 0));

/*
Statement 48
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_total_check" CHECK((total >= 0));

/*
Statement 49
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_voucher_discount_check" CHECK((voucher_discount >= 0));

/*
Statement 50
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_zero_total_check" CHECK(((payment_method = 'ZERO_TOTAL'::text) = (total = 0)));

/*
Statement 51
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY orders_order_number_key ON public.orders USING btree (order_number);

/*
Statement 52
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_order_number_key" UNIQUE USING INDEX "orders_order_number_key";

/*
Statement 53
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY orders_pkey ON public.orders USING btree (id);

/*
Statement 54
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."orders" ADD CONSTRAINT "orders_pkey" PRIMARY KEY USING INDEX "orders_pkey";

/*
Statement 55
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY orders_cod_delivered_idx ON public.orders USING btree (delivered_at) WHERE ((status = 'DELIVERED'::text) AND (payment_method = 'COD'::text));

/*
Statement 56
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY orders_not_anonymized_idx ON public.orders USING btree (placed_at) WHERE (anonymized_at IS NULL);

/*
Statement 57
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY orders_pending_payment_idx ON public.orders USING btree (placed_at) WHERE (status = 'PENDING_PAYMENT'::text);

/*
Statement 58
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY orders_ship_phone_idx ON public.orders USING btree (ship_phone_e164) WHERE (ship_phone_e164 IS NOT NULL);

/*
Statement 59
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY orders_user_placed_idx ON public.orders USING btree (user_id, placed_at DESC, id) WHERE (user_id IS NOT NULL);

/*
Statement 60
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_items" ADD CONSTRAINT "order_items_order_id_fkey" FOREIGN KEY (order_id) REFERENCES orders(id) NOT VALID;

/*
Statement 61
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_items" VALIDATE CONSTRAINT "order_items_order_id_fkey";

/*
Statement 62
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_status_history" ADD CONSTRAINT "order_status_history_order_id_fkey" FOREIGN KEY (order_id) REFERENCES orders(id) NOT VALID;

/*
Statement 63
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_status_history" VALIDATE CONSTRAINT "order_status_history_order_id_fkey";

/*
Statement 64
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
Statement 65
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY outbox_pkey ON public.outbox USING btree (id);

/*
Statement 66
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."outbox" ADD CONSTRAINT "outbox_pkey" PRIMARY KEY USING INDEX "outbox_pkey";

/*
Statement 67
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY outbox_sent_idx ON public.outbox USING btree (sent_at) WHERE (sent_at IS NOT NULL);

/*
Statement 68
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY outbox_unsent_idx ON public.outbox USING btree (id) WHERE (sent_at IS NULL);

/*
Statement 69
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."processed_events" (
	"event_id" uuid NOT NULL,
	"processed_at" timestamp with time zone DEFAULT now() NOT NULL,
	"consumer" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 70
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY processed_events_pkey ON public.processed_events USING btree (consumer, event_id);

/*
Statement 71
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."processed_events" ADD CONSTRAINT "processed_events_pkey" PRIMARY KEY USING INDEX "processed_events_pkey";

/*
Statement 72
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY processed_events_processed_at_idx ON public.processed_events USING btree (processed_at);

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_items" DROP CONSTRAINT "order_items_order_id_fkey";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."order_status_history" DROP CONSTRAINT "order_status_history_order_id_fkey";

/*
Statement 2
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."admin_audit_log";

/*
Statement 3
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."failed_events";

/*
Statement 4
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."idempotency_keys";

/*
Statement 5
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."order_items";

/*
Statement 6
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."order_status_history";

/*
Statement 7
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."orders";

/*
Statement 8
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."outbox";

/*
Statement 9
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."processed_events";
