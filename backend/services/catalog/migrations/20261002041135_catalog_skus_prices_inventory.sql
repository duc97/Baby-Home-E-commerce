-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE EXTENSION "btree_gist" WITH SCHEMA "public" VERSION "1.7";

/*
Statement 1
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
Statement 2
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY admin_audit_log_pkey ON public.admin_audit_log USING btree (id);

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."admin_audit_log" ADD CONSTRAINT "admin_audit_log_pkey" PRIMARY KEY USING INDEX "admin_audit_log_pkey";

/*
Statement 4
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY admin_audit_log_actor_idx ON public.admin_audit_log USING btree (actor_user_id, created_at DESC);

/*
Statement 5
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY admin_audit_log_entity_idx ON public.admin_audit_log USING btree (entity_type, entity_id, created_at DESC);

/*
Statement 6
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."bundle_components" (
	"bundle_sku_id" uuid NOT NULL,
	"component_sku_id" uuid NOT NULL,
	"qty" integer NOT NULL
);

/*
Statement 7
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."bundle_components" ADD CONSTRAINT "bundle_components_qty_check" CHECK((qty > 0));

/*
Statement 8
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."bundle_components" ADD CONSTRAINT "bundle_components_self_check" CHECK((bundle_sku_id <> component_sku_id));

/*
Statement 9
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY bundle_components_pkey ON public.bundle_components USING btree (bundle_sku_id, component_sku_id);

/*
Statement 10
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."bundle_components" ADD CONSTRAINT "bundle_components_pkey" PRIMARY KEY USING INDEX "bundle_components_pkey";

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."category_translations" (
	"category_id" uuid NOT NULL,
	"locale" text COLLATE "pg_catalog"."default" NOT NULL,
	"name" text COLLATE "pg_catalog"."default" NOT NULL,
	"slug" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 12
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."category_translations" ADD CONSTRAINT "category_translations_locale_check" CHECK((locale = ANY (ARRAY['vi'::text, 'en'::text])));

/*
Statement 13
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."category_translations" ADD CONSTRAINT "category_translations_name_check" CHECK((length(name) <= 120));

/*
Statement 14
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."category_translations" ADD CONSTRAINT "category_translations_category_id_fkey" FOREIGN KEY (category_id) REFERENCES categories(id) ON DELETE CASCADE NOT VALID;

/*
Statement 15
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."category_translations" VALIDATE CONSTRAINT "category_translations_category_id_fkey";

/*
Statement 16
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY category_translations_locale_slug_key ON public.category_translations USING btree (locale, slug);

/*
Statement 17
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."category_translations" ADD CONSTRAINT "category_translations_locale_slug_key" UNIQUE USING INDEX "category_translations_locale_slug_key";

/*
Statement 18
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY category_translations_pkey ON public.category_translations USING btree (category_id, locale);

/*
Statement 19
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."category_translations" ADD CONSTRAINT "category_translations_pkey" PRIMARY KEY USING INDEX "category_translations_pkey";

/*
Statement 20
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
Statement 21
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY failed_events_consumer_event_id_key ON public.failed_events USING btree (consumer, event_id);

/*
Statement 22
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."failed_events" ADD CONSTRAINT "failed_events_consumer_event_id_key" UNIQUE USING INDEX "failed_events_consumer_event_id_key";

/*
Statement 23
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY failed_events_pkey ON public.failed_events USING btree (id);

/*
Statement 24
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."failed_events" ADD CONSTRAINT "failed_events_pkey" PRIMARY KEY USING INDEX "failed_events_pkey";

/*
Statement 25
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY failed_events_open_idx ON public.failed_events USING btree (failed_at) WHERE (resolved_at IS NULL);

/*
Statement 26
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."inventory" (
	"warehouse_id" uuid NOT NULL,
	"sku_id" uuid NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"on_hand" integer NOT NULL,
	"reserved" integer DEFAULT 0 NOT NULL
);

/*
Statement 27
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory" ADD CONSTRAINT "inventory_on_hand_check" CHECK((on_hand >= 0));

/*
Statement 28
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory" ADD CONSTRAINT "inventory_reserved_check" CHECK(((reserved >= 0) AND (reserved <= on_hand)));

/*
Statement 29
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY inventory_pkey ON public.inventory USING btree (warehouse_id, sku_id);

/*
Statement 30
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory" ADD CONSTRAINT "inventory_pkey" PRIMARY KEY USING INDEX "inventory_pkey";

/*
Statement 31
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY inventory_sku_idx ON public.inventory USING btree (sku_id);

/*
Statement 32
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."inventory_lots" (
	"id" uuid NOT NULL,
	"warehouse_id" uuid NOT NULL,
	"sku_id" uuid NOT NULL,
	"received_at" timestamp with time zone DEFAULT now() NOT NULL,
	"expires_on" date,
	"on_hand" integer NOT NULL,
	"lot_code" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 33
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_lots" ADD CONSTRAINT "inventory_lots_on_hand_check" CHECK((on_hand >= 0));

/*
Statement 34
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_lots" ADD CONSTRAINT "inventory_lots_warehouse_id_sku_id_fkey" FOREIGN KEY (warehouse_id, sku_id) REFERENCES inventory(warehouse_id, sku_id) NOT VALID;

/*
Statement 35
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_lots" VALIDATE CONSTRAINT "inventory_lots_warehouse_id_sku_id_fkey";

/*
Statement 36
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY inventory_lots_pkey ON public.inventory_lots USING btree (id);

/*
Statement 37
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_lots" ADD CONSTRAINT "inventory_lots_pkey" PRIMARY KEY USING INDEX "inventory_lots_pkey";

/*
Statement 38
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY inventory_lots_warehouse_id_sku_id_lot_code_key ON public.inventory_lots USING btree (warehouse_id, sku_id, lot_code);

/*
Statement 39
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_lots" ADD CONSTRAINT "inventory_lots_warehouse_id_sku_id_lot_code_key" UNIQUE USING INDEX "inventory_lots_warehouse_id_sku_id_lot_code_key";

/*
Statement 40
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY inventory_lots_expiry_idx ON public.inventory_lots USING btree (expires_on) WHERE ((on_hand > 0) AND (expires_on IS NOT NULL));

/*
Statement 41
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY inventory_lots_fefo_idx ON public.inventory_lots USING btree (warehouse_id, sku_id, expires_on, received_at) WHERE (on_hand > 0);

/*
Statement 42
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."inventory_movements" (
	"id" uuid NOT NULL,
	"warehouse_id" uuid NOT NULL,
	"sku_id" uuid NOT NULL,
	"lot_id" uuid,
	"ref_id" uuid NOT NULL,
	"created_by" uuid,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"delta" integer NOT NULL,
	"reason" text COLLATE "pg_catalog"."default" NOT NULL,
	"note" text COLLATE "pg_catalog"."default"
);

/*
Statement 43
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_movements" ADD CONSTRAINT "inventory_movements_delta_check" CHECK((delta <> 0));

/*
Statement 44
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_movements" ADD CONSTRAINT "inventory_movements_note_check" CHECK((length(note) <= 500));

/*
Statement 45
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_movements" ADD CONSTRAINT "inventory_movements_reason_check" CHECK((reason = ANY (ARRAY['PURCHASE_RECEIPT'::text, 'SALE'::text, 'RETURN_RESTOCK'::text, 'ADJUSTMENT'::text, 'EXPIRED_WRITE_OFF'::text])));

/*
Statement 46
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_movements" ADD CONSTRAINT "inventory_movements_lot_id_fkey" FOREIGN KEY (lot_id) REFERENCES inventory_lots(id) NOT VALID;

/*
Statement 47
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_movements" VALIDATE CONSTRAINT "inventory_movements_lot_id_fkey";

/*
Statement 48
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY inventory_movements_once_key ON public.inventory_movements USING btree (reason, ref_id, warehouse_id, sku_id, lot_id) NULLS NOT DISTINCT;

/*
Statement 49
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_movements" ADD CONSTRAINT "inventory_movements_once_key" UNIQUE USING INDEX "inventory_movements_once_key";

/*
Statement 50
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY inventory_movements_pkey ON public.inventory_movements USING btree (id);

/*
Statement 51
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_movements" ADD CONSTRAINT "inventory_movements_pkey" PRIMARY KEY USING INDEX "inventory_movements_pkey";

/*
Statement 52
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY inventory_movements_sale_idx ON public.inventory_movements USING btree (created_at) WHERE (reason = ANY (ARRAY['SALE'::text, 'RETURN_RESTOCK'::text]));

/*
Statement 53
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY inventory_movements_sku_idx ON public.inventory_movements USING btree (sku_id, created_at DESC);

/*
Statement 54
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."lot_allocations" (
	"order_id" uuid NOT NULL,
	"lot_id" uuid NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"qty" integer NOT NULL
);

/*
Statement 55
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."lot_allocations" ADD CONSTRAINT "lot_allocations_qty_check" CHECK((qty > 0));

/*
Statement 56
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."lot_allocations" ADD CONSTRAINT "lot_allocations_lot_id_fkey" FOREIGN KEY (lot_id) REFERENCES inventory_lots(id) NOT VALID;

/*
Statement 57
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."lot_allocations" VALIDATE CONSTRAINT "lot_allocations_lot_id_fkey";

/*
Statement 58
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY lot_allocations_pkey ON public.lot_allocations USING btree (order_id, lot_id);

/*
Statement 59
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."lot_allocations" ADD CONSTRAINT "lot_allocations_pkey" PRIMARY KEY USING INDEX "lot_allocations_pkey";

/*
Statement 60
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY lot_allocations_lot_idx ON public.lot_allocations USING btree (lot_id);

/*
Statement 61
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."option_values" (
	"id" uuid NOT NULL,
	"option_id" uuid NOT NULL,
	"position" smallint NOT NULL,
	"labels" jsonb NOT NULL
);

/*
Statement 62
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY option_values_option_id_id_key ON public.option_values USING btree (option_id, id);

/*
Statement 63
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."option_values" ADD CONSTRAINT "option_values_option_id_id_key" UNIQUE USING INDEX "option_values_option_id_id_key";

/*
Statement 64
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY option_values_option_id_position_key ON public.option_values USING btree (option_id, "position");

/*
Statement 65
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."option_values" ADD CONSTRAINT "option_values_option_id_position_key" UNIQUE USING INDEX "option_values_option_id_position_key";

/*
Statement 66
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY option_values_pkey ON public.option_values USING btree (id);

/*
Statement 67
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."option_values" ADD CONSTRAINT "option_values_pkey" PRIMARY KEY USING INDEX "option_values_pkey";

/*
Statement 68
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
Statement 69
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY outbox_pkey ON public.outbox USING btree (id);

/*
Statement 70
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."outbox" ADD CONSTRAINT "outbox_pkey" PRIMARY KEY USING INDEX "outbox_pkey";

/*
Statement 71
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY outbox_sent_idx ON public.outbox USING btree (sent_at) WHERE (sent_at IS NOT NULL);

/*
Statement 72
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY outbox_unsent_idx ON public.outbox USING btree (id) WHERE (sent_at IS NULL);

/*
Statement 73
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."processed_events" (
	"event_id" uuid NOT NULL,
	"processed_at" timestamp with time zone DEFAULT now() NOT NULL,
	"consumer" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 74
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY processed_events_pkey ON public.processed_events USING btree (consumer, event_id);

/*
Statement 75
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."processed_events" ADD CONSTRAINT "processed_events_pkey" PRIMARY KEY USING INDEX "processed_events_pkey";

/*
Statement 76
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY processed_events_processed_at_idx ON public.processed_events USING btree (processed_at);

/*
Statement 77
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."product_images" (
	"id" uuid NOT NULL,
	"product_id" uuid NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"sort_order" integer DEFAULT 0 NOT NULL,
	"storage_key" text COLLATE "pg_catalog"."default" NOT NULL,
	"alt" jsonb DEFAULT '{}'::jsonb NOT NULL
);

/*
Statement 78
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY product_images_pkey ON public.product_images USING btree (id);

/*
Statement 79
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_images" ADD CONSTRAINT "product_images_pkey" PRIMARY KEY USING INDEX "product_images_pkey";

/*
Statement 80
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY product_images_product_idx ON public.product_images USING btree (product_id, sort_order);

/*
Statement 81
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."product_options" (
	"id" uuid NOT NULL,
	"product_id" uuid NOT NULL,
	"position" smallint NOT NULL,
	"names" jsonb NOT NULL
);

/*
Statement 82
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY product_options_pkey ON public.product_options USING btree (id);

/*
Statement 83
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_options" ADD CONSTRAINT "product_options_pkey" PRIMARY KEY USING INDEX "product_options_pkey";

/*
Statement 84
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY product_options_product_id_position_key ON public.product_options USING btree (product_id, "position");

/*
Statement 85
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_options" ADD CONSTRAINT "product_options_product_id_position_key" UNIQUE USING INDEX "product_options_product_id_position_key";

/*
Statement 86
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."option_values" ADD CONSTRAINT "option_values_option_id_fkey" FOREIGN KEY (option_id) REFERENCES product_options(id) ON DELETE CASCADE NOT VALID;

/*
Statement 87
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."option_values" VALIDATE CONSTRAINT "option_values_option_id_fkey";

/*
Statement 88
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."product_slug_history" (
	"product_id" uuid NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"locale" text COLLATE "pg_catalog"."default" NOT NULL,
	"old_slug" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 89
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY product_slug_history_pkey ON public.product_slug_history USING btree (locale, old_slug);

/*
Statement 90
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_slug_history" ADD CONSTRAINT "product_slug_history_pkey" PRIMARY KEY USING INDEX "product_slug_history_pkey";

/*
Statement 91
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."product_stats" (
	"product_id" uuid NOT NULL,
	"category_id" uuid NOT NULL,
	"refreshed_at" timestamp with time zone DEFAULT now() NOT NULL,
	"sold_count" integer DEFAULT 0 NOT NULL,
	"rating_sum" integer DEFAULT 0 NOT NULL,
	"rating_count" integer DEFAULT 0 NOT NULL
);

/*
Statement 92
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_stats" ADD CONSTRAINT "product_stats_rating_count_check" CHECK((rating_count >= 0));

/*
Statement 93
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_stats" ADD CONSTRAINT "product_stats_rating_sum_check" CHECK((rating_sum >= 0));

/*
Statement 94
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_stats" ADD CONSTRAINT "product_stats_sold_count_check" CHECK((sold_count >= 0));

/*
Statement 95
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY product_stats_pkey ON public.product_stats USING btree (product_id);

/*
Statement 96
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_stats" ADD CONSTRAINT "product_stats_pkey" PRIMARY KEY USING INDEX "product_stats_pkey";

/*
Statement 97
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY product_stats_bestseller_idx ON public.product_stats USING btree (sold_count DESC, product_id);

/*
Statement 98
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY product_stats_category_bestseller_idx ON public.product_stats USING btree (category_id, sold_count DESC, product_id);

/*
Statement 99
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_images" ADD CONSTRAINT "product_images_product_id_fkey" FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE NOT VALID;

/*
Statement 100
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_images" VALIDATE CONSTRAINT "product_images_product_id_fkey";

/*
Statement 101
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_options" ADD CONSTRAINT "product_options_product_id_fkey" FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE NOT VALID;

/*
Statement 102
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_options" VALIDATE CONSTRAINT "product_options_product_id_fkey";

/*
Statement 103
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_slug_history" ADD CONSTRAINT "product_slug_history_product_id_fkey" FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE NOT VALID;

/*
Statement 104
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_slug_history" VALIDATE CONSTRAINT "product_slug_history_product_id_fkey";

/*
Statement 105
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_stats" ADD CONSTRAINT "product_stats_product_id_fkey" FOREIGN KEY (product_id) REFERENCES products(id) NOT VALID;

/*
Statement 106
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_stats" VALIDATE CONSTRAINT "product_stats_product_id_fkey";

/*
Statement 107
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."sku_option_values" (
	"sku_id" uuid NOT NULL,
	"option_id" uuid NOT NULL,
	"value_id" uuid NOT NULL
);

/*
Statement 108
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_option_values" ADD CONSTRAINT "sku_option_values_option_id_value_id_fkey" FOREIGN KEY (option_id, value_id) REFERENCES option_values(option_id, id) NOT VALID;

/*
Statement 109
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_option_values" VALIDATE CONSTRAINT "sku_option_values_option_id_value_id_fkey";

/*
Statement 110
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY sku_option_values_pkey ON public.sku_option_values USING btree (sku_id, option_id);

/*
Statement 111
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_option_values" ADD CONSTRAINT "sku_option_values_pkey" PRIMARY KEY USING INDEX "sku_option_values_pkey";

/*
Statement 112
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."sku_price_history" (
	"id" uuid NOT NULL,
	"sku_id" uuid NOT NULL,
	"changed_by" uuid NOT NULL,
	"old_price" bigint NOT NULL,
	"new_price" bigint NOT NULL,
	"changed_at" timestamp with time zone DEFAULT now() NOT NULL
);

/*
Statement 113
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY sku_price_history_pkey ON public.sku_price_history USING btree (id);

/*
Statement 114
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_price_history" ADD CONSTRAINT "sku_price_history_pkey" PRIMARY KEY USING INDEX "sku_price_history_pkey";

/*
Statement 115
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY sku_price_history_sku_idx ON public.sku_price_history USING btree (sku_id, changed_at DESC);

/*
Statement 116
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."sku_price_schedules" (
	"id" uuid NOT NULL,
	"sku_id" uuid NOT NULL,
	"source_ref" uuid,
	"price" bigint NOT NULL,
	"starts_at" timestamp with time zone NOT NULL,
	"ends_at" timestamp with time zone NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"source" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 117
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_price_schedules" ADD CONSTRAINT "sku_price_schedules_period_check" CHECK((ends_at > starts_at));

/*
Statement 118
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_price_schedules" ADD CONSTRAINT "sku_price_schedules_price_check" CHECK((price > 0));

/*
Statement 119
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_price_schedules" ADD CONSTRAINT "sku_price_schedules_source_check" CHECK((source = ANY (ARRAY['FLASH_SALE'::text, 'CAMPAIGN'::text])));

/*
Statement 120
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY sku_price_schedules_pkey ON public.sku_price_schedules USING btree (id);

/*
Statement 121
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_price_schedules" ADD CONSTRAINT "sku_price_schedules_pkey" PRIMARY KEY USING INDEX "sku_price_schedules_pkey";

/*
Statement 122
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY sku_price_schedules_sku_id_tstzrange_excl ON public.sku_price_schedules USING gist (sku_id, tstzrange(starts_at, ends_at));

/*
Statement 123
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."sku_translations" (
	"sku_id" uuid NOT NULL,
	"locale" text COLLATE "pg_catalog"."default" NOT NULL,
	"variant_label" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 124
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_translations" ADD CONSTRAINT "sku_translations_locale_check" CHECK((locale = ANY (ARRAY['vi'::text, 'en'::text])));

/*
Statement 125
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY sku_translations_pkey ON public.sku_translations USING btree (sku_id, locale);

/*
Statement 126
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_translations" ADD CONSTRAINT "sku_translations_pkey" PRIMARY KEY USING INDEX "sku_translations_pkey";

/*
Statement 127
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."skus" (
	"id" uuid NOT NULL,
	"product_id" uuid NOT NULL,
	"price" bigint NOT NULL,
	"compare_at_price" bigint,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"weight_grams" integer NOT NULL,
	"sort_order" integer DEFAULT 0 NOT NULL,
	"is_bundle" boolean DEFAULT false NOT NULL,
	"is_active" boolean DEFAULT true NOT NULL,
	"sku_code" text COLLATE "pg_catalog"."default" NOT NULL,
	"barcode" text COLLATE "pg_catalog"."default"
);

/*
Statement 128
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."skus" ADD CONSTRAINT "skus_compare_at_price_check" CHECK(((compare_at_price IS NULL) OR (compare_at_price > price)));

/*
Statement 129
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."skus" ADD CONSTRAINT "skus_price_check" CHECK((price > 0));

/*
Statement 130
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."skus" ADD CONSTRAINT "skus_weight_grams_check" CHECK((weight_grams > 0));

/*
Statement 131
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."skus" ADD CONSTRAINT "skus_product_id_fkey" FOREIGN KEY (product_id) REFERENCES products(id) NOT VALID;

/*
Statement 132
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."skus" VALIDATE CONSTRAINT "skus_product_id_fkey";

/*
Statement 133
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY skus_barcode_key ON public.skus USING btree (barcode);

/*
Statement 134
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."skus" ADD CONSTRAINT "skus_barcode_key" UNIQUE USING INDEX "skus_barcode_key";

/*
Statement 135
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY skus_pkey ON public.skus USING btree (id);

/*
Statement 136
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."skus" ADD CONSTRAINT "skus_pkey" PRIMARY KEY USING INDEX "skus_pkey";

/*
Statement 137
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY skus_sku_code_key ON public.skus USING btree (sku_code);

/*
Statement 138
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."skus" ADD CONSTRAINT "skus_sku_code_key" UNIQUE USING INDEX "skus_sku_code_key";

/*
Statement 139
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY skus_product_id_idx ON public.skus USING btree (product_id, sort_order);

/*
Statement 140
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."bundle_components" ADD CONSTRAINT "bundle_components_bundle_sku_id_fkey" FOREIGN KEY (bundle_sku_id) REFERENCES skus(id) NOT VALID;

/*
Statement 141
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."bundle_components" VALIDATE CONSTRAINT "bundle_components_bundle_sku_id_fkey";

/*
Statement 142
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."bundle_components" ADD CONSTRAINT "bundle_components_component_sku_id_fkey" FOREIGN KEY (component_sku_id) REFERENCES skus(id) NOT VALID;

/*
Statement 143
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."bundle_components" VALIDATE CONSTRAINT "bundle_components_component_sku_id_fkey";

/*
Statement 144
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory" ADD CONSTRAINT "inventory_sku_id_fkey" FOREIGN KEY (sku_id) REFERENCES skus(id) NOT VALID;

/*
Statement 145
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory" VALIDATE CONSTRAINT "inventory_sku_id_fkey";

/*
Statement 146
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_option_values" ADD CONSTRAINT "sku_option_values_sku_id_fkey" FOREIGN KEY (sku_id) REFERENCES skus(id) ON DELETE CASCADE NOT VALID;

/*
Statement 147
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_option_values" VALIDATE CONSTRAINT "sku_option_values_sku_id_fkey";

/*
Statement 148
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_price_history" ADD CONSTRAINT "sku_price_history_sku_id_fkey" FOREIGN KEY (sku_id) REFERENCES skus(id) NOT VALID;

/*
Statement 149
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_price_history" VALIDATE CONSTRAINT "sku_price_history_sku_id_fkey";

/*
Statement 150
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_price_schedules" ADD CONSTRAINT "sku_price_schedules_sku_id_fkey" FOREIGN KEY (sku_id) REFERENCES skus(id) NOT VALID;

/*
Statement 151
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_price_schedules" VALIDATE CONSTRAINT "sku_price_schedules_sku_id_fkey";

/*
Hand-added: pg-schema-diff silently ignores EXCLUDE constraints (neither generated nor
diffed). Two schedules of one SKU must not overlap in time (database-design.html §2.2).
Unnamed on purpose, as in the schema file, so Postgres gives it the same name both ways.
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_price_schedules" ADD EXCLUDE USING gist (sku_id WITH =, tstzrange(starts_at, ends_at) WITH &&);

/*
Statement 152
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_translations" ADD CONSTRAINT "sku_translations_sku_id_fkey" FOREIGN KEY (sku_id) REFERENCES skus(id) ON DELETE CASCADE NOT VALID;

/*
Statement 153
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_translations" VALIDATE CONSTRAINT "sku_translations_sku_id_fkey";

/*
Statement 154
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."stock_reservations" (
	"order_id" uuid NOT NULL,
	"sku_id" uuid NOT NULL,
	"warehouse_id" uuid NOT NULL,
	"expires_at" timestamp with time zone NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"qty" integer NOT NULL,
	"status" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 155
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."stock_reservations" ADD CONSTRAINT "stock_reservations_qty_check" CHECK((qty > 0));

/*
Statement 156
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."stock_reservations" ADD CONSTRAINT "stock_reservations_status_check" CHECK((status = ANY (ARRAY['HELD'::text, 'COMMITTED'::text, 'RELEASED'::text])));

/*
Statement 157
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."stock_reservations" ADD CONSTRAINT "stock_reservations_warehouse_id_sku_id_fkey" FOREIGN KEY (warehouse_id, sku_id) REFERENCES inventory(warehouse_id, sku_id) NOT VALID;

/*
Statement 158
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."stock_reservations" VALIDATE CONSTRAINT "stock_reservations_warehouse_id_sku_id_fkey";

/*
Statement 159
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY stock_reservations_pkey ON public.stock_reservations USING btree (order_id, sku_id);

/*
Statement 160
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."stock_reservations" ADD CONSTRAINT "stock_reservations_pkey" PRIMARY KEY USING INDEX "stock_reservations_pkey";

/*
Statement 161
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY stock_reservations_held_expiry_idx ON public.stock_reservations USING btree (expires_at) WHERE (status = 'HELD'::text);

/*
Statement 162
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY stock_reservations_held_sku_idx ON public.stock_reservations USING btree (warehouse_id, sku_id) WHERE (status = 'HELD'::text);

/*
Statement 163
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."warehouses" (
	"id" uuid NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"is_default" boolean DEFAULT false NOT NULL,
	"is_active" boolean DEFAULT true NOT NULL,
	"code" text COLLATE "pg_catalog"."default" NOT NULL,
	"name" text COLLATE "pg_catalog"."default" NOT NULL,
	"province_code" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 164
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY warehouses_code_key ON public.warehouses USING btree (code);

/*
Statement 165
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."warehouses" ADD CONSTRAINT "warehouses_code_key" UNIQUE USING INDEX "warehouses_code_key";

/*
Statement 166
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY warehouses_pkey ON public.warehouses USING btree (id);

/*
Statement 167
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."warehouses" ADD CONSTRAINT "warehouses_pkey" PRIMARY KEY USING INDEX "warehouses_pkey";

/*
Statement 168
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY warehouses_one_default_key ON public.warehouses USING btree (is_default) WHERE is_default;

/*
Statement 169
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory" ADD CONSTRAINT "inventory_warehouse_id_fkey" FOREIGN KEY (warehouse_id) REFERENCES warehouses(id) NOT VALID;

/*
Statement 170
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory" VALIDATE CONSTRAINT "inventory_warehouse_id_fkey";

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."bundle_components" DROP CONSTRAINT "bundle_components_bundle_sku_id_fkey";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."bundle_components" DROP CONSTRAINT "bundle_components_component_sku_id_fkey";

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."category_translations" DROP CONSTRAINT "category_translations_category_id_fkey";

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory" DROP CONSTRAINT "inventory_sku_id_fkey";

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory" DROP CONSTRAINT "inventory_warehouse_id_fkey";

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_lots" DROP CONSTRAINT "inventory_lots_warehouse_id_sku_id_fkey";

/*
Statement 6
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."inventory_movements" DROP CONSTRAINT "inventory_movements_lot_id_fkey";

/*
Statement 7
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."lot_allocations" DROP CONSTRAINT "lot_allocations_lot_id_fkey";

/*
Statement 8
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."option_values" DROP CONSTRAINT "option_values_option_id_fkey";

/*
Statement 9
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_images" DROP CONSTRAINT "product_images_product_id_fkey";

/*
Statement 10
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_options" DROP CONSTRAINT "product_options_product_id_fkey";

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_slug_history" DROP CONSTRAINT "product_slug_history_product_id_fkey";

/*
Statement 12
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_stats" DROP CONSTRAINT "product_stats_product_id_fkey";

/*
Statement 13
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_option_values" DROP CONSTRAINT "sku_option_values_option_id_value_id_fkey";

/*
Statement 14
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_option_values" DROP CONSTRAINT "sku_option_values_sku_id_fkey";

/*
Statement 15
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_price_history" DROP CONSTRAINT "sku_price_history_sku_id_fkey";

/*
Statement 16
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_price_schedules" DROP CONSTRAINT "sku_price_schedules_sku_id_fkey";

/*
Statement 17
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."sku_translations" DROP CONSTRAINT "sku_translations_sku_id_fkey";

/*
Statement 18
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."skus" DROP CONSTRAINT "skus_product_id_fkey";

/*
Statement 19
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."stock_reservations" DROP CONSTRAINT "stock_reservations_warehouse_id_sku_id_fkey";

/*
Statement 20
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."admin_audit_log";

/*
Statement 21
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."bundle_components";

/*
Statement 22
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."category_translations";

/*
Statement 23
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."failed_events";

/*
Statement 24
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."inventory";

/*
Statement 25
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."inventory_lots";

/*
Statement 26
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."inventory_movements";

/*
Statement 27
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."lot_allocations";

/*
Statement 28
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."option_values";

/*
Statement 29
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."outbox";

/*
Statement 30
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."processed_events";

/*
Statement 31
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."product_images";

/*
Statement 32
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."product_options";

/*
Statement 33
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."product_slug_history";

/*
Statement 34
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."product_stats";

/*
Statement 35
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."sku_option_values";

/*
Statement 36
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."sku_price_history";

/*
Statement 37
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."sku_price_schedules";

/*
Statement 38
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."sku_translations";

/*
Statement 39
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."skus";

/*
Statement 40
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."stock_reservations";

/*
Statement 41
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."warehouses";

/*
Statement 42
  - HAS_UNTRACKABLE_DEPENDENCIES: This extension may be in use by tables, indexes, functions, triggers, etc. This statement will be ran last, so this may be OK.
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
DROP EXTENSION "btree_gist";
