-- webauthn_credentials is empty: nothing wrote to it before B4.6b, so NOT NULL without a default is safe.

-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."webauthn_credentials" ADD COLUMN "backup_eligible" boolean NOT NULL;

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."webauthn_credentials" ADD COLUMN "backup_state" boolean NOT NULL;

-- +goose Down
/*
Statement 0
  - DELETES_DATA: Deletes all values in the column
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."webauthn_credentials" DROP COLUMN "backup_eligible";

/*
Statement 1
  - DELETES_DATA: Deletes all values in the column
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."webauthn_credentials" DROP COLUMN "backup_state";
