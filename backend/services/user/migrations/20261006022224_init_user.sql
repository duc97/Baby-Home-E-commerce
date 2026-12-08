-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE EXTENSION "citext" WITH SCHEMA "public" VERSION "1.6";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."addresses" (
	"id" uuid NOT NULL,
	"user_id" uuid NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"is_default" boolean DEFAULT false NOT NULL,
	"label" text COLLATE "pg_catalog"."default" NOT NULL,
	"recipient_name" text COLLATE "pg_catalog"."default" NOT NULL,
	"phone_e164" text COLLATE "pg_catalog"."default" NOT NULL,
	"province_code" text COLLATE "pg_catalog"."default" NOT NULL,
	"ward_code" text COLLATE "pg_catalog"."default" NOT NULL,
	"street_line" text COLLATE "pg_catalog"."default" NOT NULL,
	"province_level" text COLLATE "pg_catalog"."default" GENERATED ALWAYS AS ('PROVINCE'::text) STORED NOT NULL
);

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."addresses" ADD CONSTRAINT "addresses_label_check" CHECK((length(label) <= 40));

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."addresses" ADD CONSTRAINT "addresses_recipient_name_check" CHECK((length(recipient_name) <= 100));

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."addresses" ADD CONSTRAINT "addresses_street_line_check" CHECK((length(street_line) <= 200));

/*
Statement 5
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY addresses_pkey ON public.addresses USING btree (id);

/*
Statement 6
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."addresses" ADD CONSTRAINT "addresses_pkey" PRIMARY KEY USING INDEX "addresses_pkey";

/*
Statement 7
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY addresses_one_default_key ON public.addresses USING btree (user_id) WHERE is_default;

/*
Statement 8
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY addresses_user_id_idx ON public.addresses USING btree (user_id);

/*
Statement 9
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
Statement 10
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY admin_audit_log_pkey ON public.admin_audit_log USING btree (id);

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."admin_audit_log" ADD CONSTRAINT "admin_audit_log_pkey" PRIMARY KEY USING INDEX "admin_audit_log_pkey";

/*
Statement 12
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY admin_audit_log_actor_idx ON public.admin_audit_log USING btree (actor_user_id, created_at DESC);

/*
Statement 13
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY admin_audit_log_entity_idx ON public.admin_audit_log USING btree (entity_type, entity_id, created_at DESC);

/*
Statement 14
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."admin_divisions" (
	"effective_from" date NOT NULL,
	"effective_to" date,
	"code" text COLLATE "pg_catalog"."default" NOT NULL,
	"name" text COLLATE "pg_catalog"."default" NOT NULL,
	"level" text COLLATE "pg_catalog"."default" NOT NULL,
	"parent_code" text COLLATE "pg_catalog"."default"
);

/*
Statement 15
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."admin_divisions" ADD CONSTRAINT "admin_divisions_level_check" CHECK((level = ANY (ARRAY['PROVINCE'::text, 'WARD'::text])));

/*
Statement 16
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."admin_divisions" ADD CONSTRAINT "admin_divisions_parent_check" CHECK(((level = 'PROVINCE'::text) = (parent_code IS NULL)));

/*
Statement 17
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY admin_divisions_code_level_key ON public.admin_divisions USING btree (code, level);

/*
Statement 18
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."admin_divisions" ADD CONSTRAINT "admin_divisions_code_level_key" UNIQUE USING INDEX "admin_divisions_code_level_key";

/*
Statement 19
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY admin_divisions_code_parent_code_key ON public.admin_divisions USING btree (code, parent_code);

/*
Statement 20
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."admin_divisions" ADD CONSTRAINT "admin_divisions_code_parent_code_key" UNIQUE USING INDEX "admin_divisions_code_parent_code_key";

/*
Statement 21
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY admin_divisions_pkey ON public.admin_divisions USING btree (code);

/*
Statement 22
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."admin_divisions" ADD CONSTRAINT "admin_divisions_pkey" PRIMARY KEY USING INDEX "admin_divisions_pkey";

/*
Statement 23
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY admin_divisions_parent_idx ON public.admin_divisions USING btree (parent_code) WHERE (effective_to IS NULL);

/*
Statement 24
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."addresses" ADD CONSTRAINT "addresses_province_fk" FOREIGN KEY (province_code, province_level) REFERENCES admin_divisions(code, level) NOT VALID;

/*
Statement 25
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."addresses" VALIDATE CONSTRAINT "addresses_province_fk";

/*
Statement 26
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."addresses" ADD CONSTRAINT "addresses_ward_fk" FOREIGN KEY (ward_code, province_code) REFERENCES admin_divisions(code, parent_code) NOT VALID;

/*
Statement 27
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."addresses" VALIDATE CONSTRAINT "addresses_ward_fk";

/*
Statement 28
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."admin_divisions" ADD CONSTRAINT "admin_divisions_parent_code_fkey" FOREIGN KEY (parent_code) REFERENCES admin_divisions(code) NOT VALID;

/*
Statement 29
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."admin_divisions" VALIDATE CONSTRAINT "admin_divisions_parent_code_fkey";

/*
Statement 30
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."children" (
	"id" uuid NOT NULL,
	"user_id" uuid NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"birth_month" date NOT NULL,
	"nickname" text COLLATE "pg_catalog"."default" NOT NULL,
	"gender" text COLLATE "pg_catalog"."default"
);

/*
Statement 31
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."children" ADD CONSTRAINT "children_birth_month_check" CHECK((birth_month = (date_trunc('month'::text, (birth_month)::timestamp with time zone))::date));

/*
Statement 32
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."children" ADD CONSTRAINT "children_gender_check" CHECK((gender = ANY (ARRAY['FEMALE'::text, 'MALE'::text])));

/*
Statement 33
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."children" ADD CONSTRAINT "children_nickname_check" CHECK((length(nickname) <= 40));

/*
Statement 34
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY children_pkey ON public.children USING btree (id);

/*
Statement 35
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."children" ADD CONSTRAINT "children_pkey" PRIMARY KEY USING INDEX "children_pkey";

/*
Statement 36
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY children_user_id_idx ON public.children USING btree (user_id);

/*
Statement 37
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
Statement 38
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY failed_events_consumer_event_id_key ON public.failed_events USING btree (consumer, event_id);

/*
Statement 39
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."failed_events" ADD CONSTRAINT "failed_events_consumer_event_id_key" UNIQUE USING INDEX "failed_events_consumer_event_id_key";

/*
Statement 40
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY failed_events_pkey ON public.failed_events USING btree (id);

/*
Statement 41
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."failed_events" ADD CONSTRAINT "failed_events_pkey" PRIMARY KEY USING INDEX "failed_events_pkey";

/*
Statement 42
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY failed_events_open_idx ON public.failed_events USING btree (failed_at) WHERE (resolved_at IS NULL);

/*
Statement 43
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."notification_preferences" (
	"user_id" uuid NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"enabled" boolean NOT NULL,
	"topic" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 44
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."notification_preferences" ADD CONSTRAINT "notification_preferences_topic_check" CHECK((topic = ANY (ARRAY['ORDER'::text, 'TIP'::text, 'PROMO'::text])));

/*
Statement 45
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY notification_preferences_pkey ON public.notification_preferences USING btree (user_id, topic);

/*
Statement 46
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."notification_preferences" ADD CONSTRAINT "notification_preferences_pkey" PRIMARY KEY USING INDEX "notification_preferences_pkey";

/*
Statement 47
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."otp_send_budget" (
	"hour_bucket" timestamp with time zone NOT NULL,
	"sent_count" integer DEFAULT 0 NOT NULL
);

/*
Statement 48
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."otp_send_budget" ADD CONSTRAINT "otp_send_budget_sent_count_check" CHECK((sent_count >= 0));

/*
Statement 49
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY otp_send_budget_pkey ON public.otp_send_budget USING btree (hour_bucket);

/*
Statement 50
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."otp_send_budget" ADD CONSTRAINT "otp_send_budget_pkey" PRIMARY KEY USING INDEX "otp_send_budget_pkey";

/*
Statement 51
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
Statement 52
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY outbox_pkey ON public.outbox USING btree (id);

/*
Statement 53
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."outbox" ADD CONSTRAINT "outbox_pkey" PRIMARY KEY USING INDEX "outbox_pkey";

/*
Statement 54
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY outbox_sent_idx ON public.outbox USING btree (sent_at) WHERE (sent_at IS NOT NULL);

/*
Statement 55
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY outbox_unsent_idx ON public.outbox USING btree (id) WHERE (sent_at IS NULL);

/*
Statement 56
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."processed_events" (
	"event_id" uuid NOT NULL,
	"processed_at" timestamp with time zone DEFAULT now() NOT NULL,
	"consumer" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 57
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY processed_events_pkey ON public.processed_events USING btree (consumer, event_id);

/*
Statement 58
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."processed_events" ADD CONSTRAINT "processed_events_pkey" PRIMARY KEY USING INDEX "processed_events_pkey";

/*
Statement 59
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY processed_events_processed_at_idx ON public.processed_events USING btree (processed_at);

/*
Statement 60
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."refresh_tokens" (
	"id" uuid NOT NULL,
	"family_id" uuid NOT NULL,
	"user_id" uuid NOT NULL,
	"parent_id" uuid,
	"expires_at" timestamp with time zone NOT NULL,
	"used_at" timestamp with time zone,
	"revoked_at" timestamp with time zone,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"token_hash" bytea NOT NULL,
	"device_info" text COLLATE "pg_catalog"."default"
);

/*
Statement 61
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refresh_tokens" ADD CONSTRAINT "refresh_tokens_device_info_check" CHECK((length(device_info) <= 200));

/*
Statement 62
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY refresh_tokens_pkey ON public.refresh_tokens USING btree (id);

/*
Statement 63
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refresh_tokens" ADD CONSTRAINT "refresh_tokens_pkey" PRIMARY KEY USING INDEX "refresh_tokens_pkey";

/*
Statement 64
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY refresh_tokens_token_hash_key ON public.refresh_tokens USING btree (token_hash);

/*
Statement 65
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refresh_tokens" ADD CONSTRAINT "refresh_tokens_token_hash_key" UNIQUE USING INDEX "refresh_tokens_token_hash_key";

/*
Statement 66
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY refresh_tokens_expires_idx ON public.refresh_tokens USING btree (expires_at);

/*
Statement 67
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY refresh_tokens_family_idx ON public.refresh_tokens USING btree (family_id);

/*
Statement 68
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY refresh_tokens_user_active_idx ON public.refresh_tokens USING btree (user_id) WHERE (revoked_at IS NULL);

/*
Statement 69
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."user_consents" (
	"id" uuid NOT NULL,
	"user_id" uuid NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"granted" boolean NOT NULL,
	"purpose" text COLLATE "pg_catalog"."default" NOT NULL,
	"policy_version" text COLLATE "pg_catalog"."default" NOT NULL,
	"source" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 70
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_consents" ADD CONSTRAINT "user_consents_purpose_check" CHECK((purpose = ANY (ARRAY['TERMS'::text, 'PERSONALIZATION'::text, 'MARKETING'::text, 'CHILD_DATA'::text])));

/*
Statement 71
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_consents" ADD CONSTRAINT "user_consents_source_check" CHECK((source = ANY (ARRAY['WEB'::text, 'IOS'::text, 'ANDROID'::text, 'SUPPORT'::text])));

/*
Statement 72
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY user_consents_pkey ON public.user_consents USING btree (id);

/*
Statement 73
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_consents" ADD CONSTRAINT "user_consents_pkey" PRIMARY KEY USING INDEX "user_consents_pkey";

/*
Statement 74
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY user_consents_current_idx ON public.user_consents USING btree (user_id, purpose, created_at DESC);

/*
Statement 75
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."user_roles" (
	"user_id" uuid NOT NULL,
	"granted_by" uuid NOT NULL,
	"granted_at" timestamp with time zone DEFAULT now() NOT NULL,
	"role" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 76
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_roles" ADD CONSTRAINT "user_roles_role_check" CHECK((role = ANY (ARRAY['ADMIN'::text, 'CONTENT_EDITOR'::text, 'SUPPORT'::text])));

/*
Statement 77
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY user_roles_pkey ON public.user_roles USING btree (user_id, role);

/*
Statement 78
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_roles" ADD CONSTRAINT "user_roles_pkey" PRIMARY KEY USING INDEX "user_roles_pkey";

/*
Statement 79
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."users" (
	"id" uuid NOT NULL,
	"deleted_at" timestamp with time zone,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"date_of_birth" date,
	"version" integer DEFAULT 0 NOT NULL,
	"full_name" text COLLATE "pg_catalog"."default",
	"password_hash" text COLLATE "pg_catalog"."default",
	"status" text COLLATE "pg_catalog"."default" DEFAULT 'ACTIVE'::text NOT NULL,
	"parenting_stage" text COLLATE "pg_catalog"."default",
	"province_code" text COLLATE "pg_catalog"."default",
	"email" citext COLLATE "pg_catalog"."default",
	"phone_e164" text COLLATE "pg_catalog"."default"
);

/*
Statement 80
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."users" ADD CONSTRAINT "users_active_has_phone_check" CHECK(((status = 'DELETED'::text) OR (phone_e164 IS NOT NULL)));

/*
Statement 81
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."users" ADD CONSTRAINT "users_deleted_check" CHECK(((status = 'DELETED'::text) = (deleted_at IS NOT NULL)));

/*
Statement 82
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."users" ADD CONSTRAINT "users_deleted_scrubbed_check" CHECK(((status <> 'DELETED'::text) OR ((phone_e164 IS NULL) AND (email IS NULL) AND (full_name IS NULL) AND (date_of_birth IS NULL) AND (province_code IS NULL) AND (parenting_stage IS NULL) AND (password_hash IS NULL))));

/*
Statement 83
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."users" ADD CONSTRAINT "users_full_name_check" CHECK((length(full_name) <= 100));

/*
Statement 84
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."users" ADD CONSTRAINT "users_parenting_stage_check" CHECK((parenting_stage = ANY (ARRAY['PREGNANT'::text, 'NEWBORN'::text, 'TODDLER'::text, 'PRESCHOOL'::text, 'OTHER'::text])));

/*
Statement 85
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."users" ADD CONSTRAINT "users_status_check" CHECK((status = ANY (ARRAY['ACTIVE'::text, 'LOCKED'::text, 'DELETED'::text])));

/*
Statement 86
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."users" ADD CONSTRAINT "users_province_fk" FOREIGN KEY (province_code) REFERENCES admin_divisions(code) NOT VALID;

/*
Statement 87
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."users" VALIDATE CONSTRAINT "users_province_fk";

/*
Statement 88
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY users_email_key ON public.users USING btree (email);

/*
Statement 89
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."users" ADD CONSTRAINT "users_email_key" UNIQUE USING INDEX "users_email_key";

/*
Statement 90
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY users_phone_e164_key ON public.users USING btree (phone_e164);

/*
Statement 91
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."users" ADD CONSTRAINT "users_phone_e164_key" UNIQUE USING INDEX "users_phone_e164_key";

/*
Statement 92
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY users_pkey ON public.users USING btree (id);

/*
Statement 93
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."users" ADD CONSTRAINT "users_pkey" PRIMARY KEY USING INDEX "users_pkey";

/*
Statement 94
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."addresses" ADD CONSTRAINT "addresses_user_id_fkey" FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE NOT VALID;

/*
Statement 95
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."addresses" VALIDATE CONSTRAINT "addresses_user_id_fkey";

/*
Statement 96
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."children" ADD CONSTRAINT "children_user_id_fkey" FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE NOT VALID;

/*
Statement 97
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."children" VALIDATE CONSTRAINT "children_user_id_fkey";

/*
Statement 98
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."notification_preferences" ADD CONSTRAINT "notification_preferences_user_id_fkey" FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE NOT VALID;

/*
Statement 99
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."notification_preferences" VALIDATE CONSTRAINT "notification_preferences_user_id_fkey";

/*
Statement 100
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refresh_tokens" ADD CONSTRAINT "refresh_tokens_user_id_fkey" FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE NOT VALID;

/*
Statement 101
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refresh_tokens" VALIDATE CONSTRAINT "refresh_tokens_user_id_fkey";

/*
Statement 102
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_consents" ADD CONSTRAINT "user_consents_user_id_fkey" FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE NOT VALID;

/*
Statement 103
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_consents" VALIDATE CONSTRAINT "user_consents_user_id_fkey";

/*
Statement 104
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_roles" ADD CONSTRAINT "user_roles_granted_by_fkey" FOREIGN KEY (granted_by) REFERENCES users(id) NOT VALID;

/*
Statement 105
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_roles" VALIDATE CONSTRAINT "user_roles_granted_by_fkey";

/*
Statement 106
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_roles" ADD CONSTRAINT "user_roles_user_id_fkey" FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE NOT VALID;

/*
Statement 107
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_roles" VALIDATE CONSTRAINT "user_roles_user_id_fkey";

/*
Statement 108
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."webauthn_credentials" (
	"id" uuid NOT NULL,
	"user_id" uuid NOT NULL,
	"sign_count" bigint DEFAULT 0 NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"last_used_at" timestamp with time zone,
	"credential_id" bytea NOT NULL,
	"public_key" bytea NOT NULL,
	"label" text COLLATE "pg_catalog"."default"
);

/*
Statement 109
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."webauthn_credentials" ADD CONSTRAINT "webauthn_credentials_label_check" CHECK((length(label) <= 60));

/*
Statement 110
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."webauthn_credentials" ADD CONSTRAINT "webauthn_credentials_user_id_fkey" FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE NOT VALID;

/*
Statement 111
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."webauthn_credentials" VALIDATE CONSTRAINT "webauthn_credentials_user_id_fkey";

/*
Statement 112
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY webauthn_credentials_credential_id_key ON public.webauthn_credentials USING btree (credential_id);

/*
Statement 113
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."webauthn_credentials" ADD CONSTRAINT "webauthn_credentials_credential_id_key" UNIQUE USING INDEX "webauthn_credentials_credential_id_key";

/*
Statement 114
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY webauthn_credentials_pkey ON public.webauthn_credentials USING btree (id);

/*
Statement 115
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."webauthn_credentials" ADD CONSTRAINT "webauthn_credentials_pkey" PRIMARY KEY USING INDEX "webauthn_credentials_pkey";

/*
Statement 116
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY webauthn_credentials_user_idx ON public.webauthn_credentials USING btree (user_id);

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."addresses" DROP CONSTRAINT "addresses_province_fk";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."addresses" DROP CONSTRAINT "addresses_user_id_fkey";

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."addresses" DROP CONSTRAINT "addresses_ward_fk";

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."admin_divisions" DROP CONSTRAINT "admin_divisions_parent_code_fkey";

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."children" DROP CONSTRAINT "children_user_id_fkey";

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."notification_preferences" DROP CONSTRAINT "notification_preferences_user_id_fkey";

/*
Statement 6
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."refresh_tokens" DROP CONSTRAINT "refresh_tokens_user_id_fkey";

/*
Statement 7
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_consents" DROP CONSTRAINT "user_consents_user_id_fkey";

/*
Statement 8
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_roles" DROP CONSTRAINT "user_roles_granted_by_fkey";

/*
Statement 9
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."user_roles" DROP CONSTRAINT "user_roles_user_id_fkey";

/*
Statement 10
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."users" DROP CONSTRAINT "users_province_fk";

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."webauthn_credentials" DROP CONSTRAINT "webauthn_credentials_user_id_fkey";

/*
Statement 12
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."addresses";

/*
Statement 13
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."admin_audit_log";

/*
Statement 14
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."admin_divisions";

/*
Statement 15
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."children";

/*
Statement 16
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."failed_events";

/*
Statement 17
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."notification_preferences";

/*
Statement 18
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."otp_send_budget";

/*
Statement 19
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."outbox";

/*
Statement 20
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."processed_events";

/*
Statement 21
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."refresh_tokens";

/*
Statement 22
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."user_consents";

/*
Statement 23
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."user_roles";

/*
Statement 24
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."users";

/*
Statement 25
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."webauthn_credentials";

/*
Statement 26
  - HAS_UNTRACKABLE_DEPENDENCIES: This extension may be in use by tables, indexes, functions, triggers, etc. This statement will be ran last, so this may be OK.
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
DROP EXTENSION "citext";
