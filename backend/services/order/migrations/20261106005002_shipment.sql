-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."shipment_events" (
	"id" uuid NOT NULL,
	"shipment_id" uuid NOT NULL,
	"raw_scrubbed_at" timestamp with time zone,
	"occurred_at" timestamp with time zone NOT NULL,
	"received_at" timestamp with time zone DEFAULT now() NOT NULL,
	"carrier_event_key" text COLLATE "pg_catalog"."default" NOT NULL,
	"status" text COLLATE "pg_catalog"."default" NOT NULL,
	"raw" jsonb
);

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipment_events" ADD CONSTRAINT "shipment_events_raw_check" CHECK(((raw IS NULL) = (raw_scrubbed_at IS NOT NULL)));

/*
Statement 2
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY shipment_events_pkey ON public.shipment_events USING btree (id);

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipment_events" ADD CONSTRAINT "shipment_events_pkey" PRIMARY KEY USING INDEX "shipment_events_pkey";

/*
Statement 4
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY shipment_events_shipment_id_carrier_event_key_key ON public.shipment_events USING btree (shipment_id, carrier_event_key);

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipment_events" ADD CONSTRAINT "shipment_events_shipment_id_carrier_event_key_key" UNIQUE USING INDEX "shipment_events_shipment_id_carrier_event_key_key";

/*
Statement 6
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY shipment_events_scrub_idx ON public.shipment_events USING btree (received_at) WHERE (raw IS NOT NULL);

/*
Statement 7
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."shipments" (
	"id" uuid NOT NULL,
	"order_id" uuid NOT NULL,
	"fee" bigint NOT NULL,
	"cod_amount" bigint DEFAULT 0 NOT NULL,
	"last_event_at" timestamp with time zone,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"weight_grams" integer NOT NULL,
	"carrier" text COLLATE "pg_catalog"."default" NOT NULL,
	"tracking_code" text COLLATE "pg_catalog"."default",
	"status" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 8
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipments" ADD CONSTRAINT "shipments_carrier_check" CHECK((carrier = ANY (ARRAY['GHN'::text, 'GHTK'::text, 'VIETTEL_POST'::text])));

/*
Statement 9
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipments" ADD CONSTRAINT "shipments_cod_amount_check" CHECK((cod_amount >= 0));

/*
Statement 10
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipments" ADD CONSTRAINT "shipments_fee_check" CHECK((fee >= 0));

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipments" ADD CONSTRAINT "shipments_status_check" CHECK((status = ANY (ARRAY['CREATED'::text, 'PICKED_UP'::text, 'IN_TRANSIT'::text, 'DELIVERED'::text, 'DELIVERY_FAILED'::text, 'RETURNING_TO_SENDER'::text, 'RETURNED'::text, 'CANCELLED'::text])));

/*
Statement 12
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipments" ADD CONSTRAINT "shipments_weight_grams_check" CHECK((weight_grams > 0));

/*
Statement 13
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipments" ADD CONSTRAINT "shipments_order_id_fkey" FOREIGN KEY (order_id) REFERENCES orders(id) NOT VALID;

/*
Statement 14
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipments" VALIDATE CONSTRAINT "shipments_order_id_fkey";

/*
Statement 15
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY shipments_pkey ON public.shipments USING btree (id);

/*
Statement 16
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipments" ADD CONSTRAINT "shipments_pkey" PRIMARY KEY USING INDEX "shipments_pkey";

/*
Statement 17
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY shipments_live_idx ON public.shipments USING btree (order_id) WHERE (status <> 'CANCELLED'::text);

/*
Statement 18
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY shipments_tracking_idx ON public.shipments USING btree (carrier, tracking_code) WHERE (status <> 'CANCELLED'::text);

/*
Statement 19
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipment_events" ADD CONSTRAINT "shipment_events_shipment_id_fkey" FOREIGN KEY (shipment_id) REFERENCES shipments(id) NOT VALID;

/*
Statement 20
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipment_events" VALIDATE CONSTRAINT "shipment_events_shipment_id_fkey";

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipment_events" DROP CONSTRAINT "shipment_events_shipment_id_fkey";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."shipments" DROP CONSTRAINT "shipments_order_id_fkey";

/*
Statement 2
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."shipment_events";

/*
Statement 3
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."shipments";
