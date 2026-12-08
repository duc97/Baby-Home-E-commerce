-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."pending_admin_actions" (
	"id" uuid NOT NULL,
	"target_user" uuid NOT NULL,
	"requested_by" uuid NOT NULL,
	"decided_by" uuid,
	"requested_at" timestamp with time zone DEFAULT now() NOT NULL,
	"expires_at" timestamp with time zone DEFAULT (now() + '24:00:00'::interval) NOT NULL,
	"decided_at" timestamp with time zone,
	"action" text COLLATE "pg_catalog"."default" NOT NULL,
	"role" text COLLATE "pg_catalog"."default",
	"status" text COLLATE "pg_catalog"."default" DEFAULT 'PENDING'::text NOT NULL
);

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" ADD CONSTRAINT "pending_admin_actions_action_check" CHECK((action = ANY (ARRAY['role.grant'::text, 'role.revoke'::text, 'passkey.enroll_code'::text])));

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" ADD CONSTRAINT "pending_admin_actions_decided" CHECK(((status = 'PENDING'::text) = (decided_by IS NULL)));

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" ADD CONSTRAINT "pending_admin_actions_distinct_people" CHECK(((decided_by IS NULL) OR (decided_by <> requested_by)));

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" ADD CONSTRAINT "pending_admin_actions_role_check" CHECK((role = ANY (ARRAY['ADMIN'::text, 'CONTENT_EDITOR'::text, 'SUPPORT'::text])));

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" ADD CONSTRAINT "pending_admin_actions_status_check" CHECK((status = ANY (ARRAY['PENDING'::text, 'EXECUTED'::text, 'REJECTED'::text])));

/*
Statement 6
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY pending_admin_actions_pkey ON public.pending_admin_actions USING btree (id);

/*
Statement 7
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" ADD CONSTRAINT "pending_admin_actions_pkey" PRIMARY KEY USING INDEX "pending_admin_actions_pkey";

/*
Statement 8
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY pending_admin_actions_pending_idx ON public.pending_admin_actions USING btree (requested_at) WHERE (status = 'PENDING'::text);

/*
Statement 9
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" ADD CONSTRAINT "pending_admin_actions_decided_by_fkey" FOREIGN KEY (decided_by) REFERENCES users(id) NOT VALID;

/*
Statement 10
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" VALIDATE CONSTRAINT "pending_admin_actions_decided_by_fkey";

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" ADD CONSTRAINT "pending_admin_actions_requested_by_fkey" FOREIGN KEY (requested_by) REFERENCES users(id) NOT VALID;

/*
Statement 12
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" VALIDATE CONSTRAINT "pending_admin_actions_requested_by_fkey";

/*
Statement 13
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" ADD CONSTRAINT "pending_admin_actions_target_user_fkey" FOREIGN KEY (target_user) REFERENCES users(id) NOT VALID;

/*
Statement 14
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" VALIDATE CONSTRAINT "pending_admin_actions_target_user_fkey";

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" DROP CONSTRAINT "pending_admin_actions_decided_by_fkey";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" DROP CONSTRAINT "pending_admin_actions_requested_by_fkey";

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_admin_actions" DROP CONSTRAINT "pending_admin_actions_target_user_fkey";

/*
Statement 3
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."pending_admin_actions";
