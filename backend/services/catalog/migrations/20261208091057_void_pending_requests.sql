-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" DROP CONSTRAINT "pending_price_changes_decided";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" DROP CONSTRAINT "pending_price_changes_status_check";

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" ADD CONSTRAINT "pending_price_changes_decided" CHECK(((status = ANY (ARRAY['PENDING'::text, 'VOIDED'::text])) = (decided_by IS NULL))) NOT VALID;

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" VALIDATE CONSTRAINT "pending_price_changes_decided";

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" ADD CONSTRAINT "pending_price_changes_status_check" CHECK((status = ANY (ARRAY['PENDING'::text, 'EXECUTED'::text, 'REJECTED'::text, 'VOIDED'::text]))) NOT VALID;

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" VALIDATE CONSTRAINT "pending_price_changes_status_check";

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" DROP CONSTRAINT "pending_price_changes_decided";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" DROP CONSTRAINT "pending_price_changes_status_check";

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" ADD CONSTRAINT "pending_price_changes_decided" CHECK(((status = 'PENDING'::text) = (decided_by IS NULL))) NOT VALID;

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" VALIDATE CONSTRAINT "pending_price_changes_decided";

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" ADD CONSTRAINT "pending_price_changes_status_check" CHECK((status = ANY (ARRAY['PENDING'::text, 'EXECUTED'::text, 'REJECTED'::text]))) NOT VALID;

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."pending_price_changes" VALIDATE CONSTRAINT "pending_price_changes_status_check";
