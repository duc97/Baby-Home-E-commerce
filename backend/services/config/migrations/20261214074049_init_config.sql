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
CREATE TABLE "public"."config_applied" (
	"version" bigint NOT NULL,
	"reported_at" timestamp with time zone DEFAULT now() NOT NULL,
	"schema_max" integer NOT NULL,
	"device_id" text COLLATE "pg_catalog"."default" NOT NULL,
	"scope_id" text COLLATE "pg_catalog"."default" NOT NULL,
	"status" text COLLATE "pg_catalog"."default" NOT NULL,
	"error" text COLLATE "pg_catalog"."default" DEFAULT ''::text NOT NULL
);

/*
Statement 6
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_applied" ADD CONSTRAINT "config_applied_device_format" CHECK((device_id ~ '^[a-z0-9][a-z0-9_-]{0,62}$'::text));

/*
Statement 7
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_applied" ADD CONSTRAINT "config_applied_error_check" CHECK((length(error) <= 500));

/*
Statement 8
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_applied" ADD CONSTRAINT "config_applied_schema_max_check" CHECK((schema_max >= 1));

/*
Statement 9
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_applied" ADD CONSTRAINT "config_applied_status_check" CHECK((status = ANY (ARRAY['applied'::text, 'rejected'::text, 'pending_restart'::text])));

/*
Statement 10
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY config_applied_pkey ON public.config_applied USING btree (device_id, scope_id);

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_applied" ADD CONSTRAINT "config_applied_pkey" PRIMARY KEY USING INDEX "config_applied_pkey";

/*
Statement 12
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY config_applied_scope_idx ON public.config_applied USING btree (scope_id, device_id);

/*
Statement 13
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."config_heads" (
	"version" bigint NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"scope_id" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 14
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_heads" ADD CONSTRAINT "config_heads_scope_format" CHECK((scope_id ~ '^[a-z0-9][a-z0-9_-]{0,62}$'::text));

/*
Statement 15
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_heads" ADD CONSTRAINT "config_heads_version_check" CHECK((version >= 1));

/*
Statement 16
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY config_heads_pkey ON public.config_heads USING btree (scope_id);

/*
Statement 17
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_heads" ADD CONSTRAINT "config_heads_pkey" PRIMARY KEY USING INDEX "config_heads_pkey";

/*
Statement 18
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."config_versions" (
	"created_by" uuid NOT NULL,
	"version" bigint NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"schema_version" integer NOT NULL,
	"scope_id" text COLLATE "pg_catalog"."default" NOT NULL,
	"payload" jsonb NOT NULL,
	"comment" text COLLATE "pg_catalog"."default" DEFAULT ''::text NOT NULL
);

/*
Statement 19
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_versions" ADD CONSTRAINT "config_versions_comment_check" CHECK((length(comment) <= 500));

/*
Statement 20
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_versions" ADD CONSTRAINT "config_versions_payload_check" CHECK((jsonb_typeof(payload) = 'object'::text));

/*
Statement 21
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_versions" ADD CONSTRAINT "config_versions_payload_size" CHECK((octet_length((payload)::text) <= 1048576));

/*
Statement 22
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_versions" ADD CONSTRAINT "config_versions_schema_version_check" CHECK((schema_version >= 1));

/*
Statement 23
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_versions" ADD CONSTRAINT "config_versions_scope_format" CHECK((scope_id ~ '^[a-z0-9][a-z0-9_-]{0,62}$'::text));

/*
Statement 24
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_versions" ADD CONSTRAINT "config_versions_version_check" CHECK((version >= 1));

/*
Statement 25
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY config_versions_pkey ON public.config_versions USING btree (scope_id, version);

/*
Statement 26
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_versions" ADD CONSTRAINT "config_versions_pkey" PRIMARY KEY USING INDEX "config_versions_pkey";

/*
Statement 27
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_applied" ADD CONSTRAINT "config_applied_version_fk" FOREIGN KEY (scope_id, version) REFERENCES config_versions(scope_id, version) NOT VALID;

/*
Statement 28
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_applied" VALIDATE CONSTRAINT "config_applied_version_fk";

/*
Statement 29
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_heads" ADD CONSTRAINT "config_heads_version_fk" FOREIGN KEY (scope_id, version) REFERENCES config_versions(scope_id, version) DEFERRABLE INITIALLY DEFERRED NOT VALID;

/*
Statement 30
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_heads" VALIDATE CONSTRAINT "config_heads_version_fk";

/*
Statement 31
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
Statement 32
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY outbox_pkey ON public.outbox USING btree (id);

/*
Statement 33
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."outbox" ADD CONSTRAINT "outbox_pkey" PRIMARY KEY USING INDEX "outbox_pkey";

/*
Statement 34
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY outbox_sent_idx ON public.outbox USING btree (sent_at) WHERE (sent_at IS NOT NULL);

/*
Statement 35
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY outbox_unsent_idx ON public.outbox USING btree (id) WHERE (sent_at IS NULL);

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_applied" DROP CONSTRAINT "config_applied_version_fk";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."config_heads" DROP CONSTRAINT "config_heads_version_fk";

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
DROP TABLE "public"."config_applied";

/*
Statement 4
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."config_heads";

/*
Statement 5
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."config_versions";

/*
Statement 6
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."outbox";
