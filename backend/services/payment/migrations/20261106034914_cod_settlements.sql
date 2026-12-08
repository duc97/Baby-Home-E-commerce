-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."cod_settlement_lines" (
	"settlement_id" uuid NOT NULL,
	"order_id" uuid NOT NULL,
	"amount" bigint NOT NULL
);

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."cod_settlement_lines" ADD CONSTRAINT "cod_settlement_lines_amount_check" CHECK((amount >= 0));

/*
Statement 2
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY cod_settlement_lines_pkey ON public.cod_settlement_lines USING btree (settlement_id, order_id);

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."cod_settlement_lines" ADD CONSTRAINT "cod_settlement_lines_pkey" PRIMARY KEY USING INDEX "cod_settlement_lines_pkey";

/*
Statement 4
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY cod_settlement_lines_order_idx ON public.cod_settlement_lines USING btree (order_id);

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."cod_settlements" (
	"id" uuid NOT NULL,
	"total_amount" bigint NOT NULL,
	"imported_at" timestamp with time zone DEFAULT now() NOT NULL,
	"period_start" date NOT NULL,
	"period_end" date NOT NULL,
	"carrier" text COLLATE "pg_catalog"."default" NOT NULL,
	"statement_ref" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 6
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."cod_settlements" ADD CONSTRAINT "cod_settlements_total_amount_check" CHECK((total_amount >= 0));

/*
Statement 7
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY cod_settlements_carrier_statement_ref_key ON public.cod_settlements USING btree (carrier, statement_ref);

/*
Statement 8
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."cod_settlements" ADD CONSTRAINT "cod_settlements_carrier_statement_ref_key" UNIQUE USING INDEX "cod_settlements_carrier_statement_ref_key";

/*
Statement 9
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY cod_settlements_pkey ON public.cod_settlements USING btree (id);

/*
Statement 10
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."cod_settlements" ADD CONSTRAINT "cod_settlements_pkey" PRIMARY KEY USING INDEX "cod_settlements_pkey";

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."cod_settlement_lines" ADD CONSTRAINT "cod_settlement_lines_settlement_id_fkey" FOREIGN KEY (settlement_id) REFERENCES cod_settlements(id) NOT VALID;

/*
Statement 12
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."cod_settlement_lines" VALIDATE CONSTRAINT "cod_settlement_lines_settlement_id_fkey";

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."cod_settlement_lines" DROP CONSTRAINT "cod_settlement_lines_settlement_id_fkey";

/*
Statement 1
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."cod_settlement_lines";

/*
Statement 2
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."cod_settlements";
