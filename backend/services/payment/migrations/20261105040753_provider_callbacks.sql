-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."payments" ADD COLUMN "provider_transaction_date" timestamp with time zone;

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."provider_callbacks" (
	"id" uuid NOT NULL,
	"payment_id" uuid,
	"received_at" timestamp with time zone DEFAULT now() NOT NULL,
	"processed_at" timestamp with time zone,
	"signature_valid" boolean NOT NULL,
	"amount_matches" boolean,
	"provider" text COLLATE "pg_catalog"."default" NOT NULL,
	"dedup_key" text COLLATE "pg_catalog"."default" NOT NULL,
	"payload" jsonb NOT NULL
);

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."provider_callbacks" ADD CONSTRAINT "provider_callbacks_payment_id_fkey" FOREIGN KEY (payment_id) REFERENCES payments(id) NOT VALID;

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."provider_callbacks" VALIDATE CONSTRAINT "provider_callbacks_payment_id_fkey";

/*
Statement 4
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY provider_callbacks_pkey ON public.provider_callbacks USING btree (id);

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."provider_callbacks" ADD CONSTRAINT "provider_callbacks_pkey" PRIMARY KEY USING INDEX "provider_callbacks_pkey";

/*
Statement 6
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY provider_callbacks_dedup_key ON public.provider_callbacks USING btree (provider, dedup_key) WHERE signature_valid;

/*
Statement 7
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY provider_callbacks_payment_idx ON public.provider_callbacks USING btree (payment_id);

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."provider_callbacks" DROP CONSTRAINT "provider_callbacks_payment_id_fkey";

/*
Statement 1
  - DELETES_DATA: Deletes all values in the column
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."payments" DROP COLUMN "provider_transaction_date";

/*
Statement 2
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."provider_callbacks";
