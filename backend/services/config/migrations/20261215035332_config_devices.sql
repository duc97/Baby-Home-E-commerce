-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."config_devices" (
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"revoked_at" timestamp with time zone,
	"device_id" text COLLATE "pg_catalog"."default" NOT NULL,
	"scope_id" text COLLATE "pg_catalog"."default" NOT NULL,
	"token_hash" bytea NOT NULL
);

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_devices" ADD CONSTRAINT "config_devices_device_format" CHECK((device_id ~ '^[a-z0-9][a-z0-9_-]{0,62}$'::text));

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_devices" ADD CONSTRAINT "config_devices_scope_format" CHECK((scope_id ~ '^[a-z0-9][a-z0-9_-]{0,62}$'::text));

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_devices" ADD CONSTRAINT "config_devices_token_hash_len" CHECK((octet_length(token_hash) = 32));

/*
Statement 4
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY config_devices_pkey ON public.config_devices USING btree (device_id);

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_devices" ADD CONSTRAINT "config_devices_pkey" PRIMARY KEY USING INDEX "config_devices_pkey";

/*
Statement 6
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY config_devices_scope_idx ON public.config_devices USING btree (scope_id, device_id);

-- +goose Down
/*
Statement 0
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."config_devices";
