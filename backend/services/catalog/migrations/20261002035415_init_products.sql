-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE EXTENSION "pg_trgm" WITH SCHEMA "public" VERSION "1.6";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE EXTENSION "unaccent" WITH SCHEMA "public" VERSION "1.1";

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE OR REPLACE FUNCTION public.f_unaccent(text)
 RETURNS text
 LANGUAGE sql
 IMMUTABLE PARALLEL SAFE STRICT
AS $function$ SELECT public.unaccent('public.unaccent'::regdictionary, $1) $function$
;

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."brands" (
	"id" uuid NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"name" text COLLATE "pg_catalog"."default" NOT NULL,
	"slug" text COLLATE "pg_catalog"."default" NOT NULL,
	"origin_country" character(2) COLLATE "pg_catalog"."default"
);

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."brands" ADD CONSTRAINT "brands_name_check" CHECK((length(name) <= 120));

/*
Statement 5
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY brands_pkey ON public.brands USING btree (id);

/*
Statement 6
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."brands" ADD CONSTRAINT "brands_pkey" PRIMARY KEY USING INDEX "brands_pkey";

/*
Statement 7
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY brands_slug_key ON public.brands USING btree (slug);

/*
Statement 8
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."brands" ADD CONSTRAINT "brands_slug_key" UNIQUE USING INDEX "brands_slug_key";

/*
Statement 9
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."categories" (
	"id" uuid NOT NULL,
	"parent_id" uuid,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"sort_order" integer DEFAULT 0 NOT NULL,
	"is_active" boolean DEFAULT true NOT NULL,
	"path" uuid[] NOT NULL
);

/*
Statement 10
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."categories" ADD CONSTRAINT "categories_path_check" CHECK((path[array_length(path, 1)] = id));

/*
Statement 11
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY categories_pkey ON public.categories USING btree (id);

/*
Statement 12
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."categories" ADD CONSTRAINT "categories_pkey" PRIMARY KEY USING INDEX "categories_pkey";

/*
Statement 13
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY categories_parent_id_idx ON public.categories USING btree (parent_id);

/*
Statement 14
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."categories" ADD CONSTRAINT "categories_parent_id_fkey" FOREIGN KEY (parent_id) REFERENCES categories(id) NOT VALID;

/*
Statement 15
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."categories" VALIDATE CONSTRAINT "categories_parent_id_fkey";

/*
Statement 16
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."product_translations" (
	"product_id" uuid NOT NULL,
	"locale" text COLLATE "pg_catalog"."default" NOT NULL,
	"name" text COLLATE "pg_catalog"."default" NOT NULL,
	"slug" text COLLATE "pg_catalog"."default" NOT NULL,
	"description" text COLLATE "pg_catalog"."default" DEFAULT ''::text NOT NULL,
	"search_name" text COLLATE "pg_catalog"."default" GENERATED ALWAYS AS (lower(f_unaccent(name))) STORED
);

/*
Statement 17
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_translations" ADD CONSTRAINT "product_translations_description_check" CHECK((length(description) <= 20000));

/*
Statement 18
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_translations" ADD CONSTRAINT "product_translations_locale_check" CHECK((locale = ANY (ARRAY['vi'::text, 'en'::text])));

/*
Statement 19
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_translations" ADD CONSTRAINT "product_translations_name_check" CHECK((length(name) <= 200));

/*
Statement 20
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY product_translations_locale_slug_key ON public.product_translations USING btree (locale, slug);

/*
Statement 21
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_translations" ADD CONSTRAINT "product_translations_locale_slug_key" UNIQUE USING INDEX "product_translations_locale_slug_key";

/*
Statement 22
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY product_translations_pkey ON public.product_translations USING btree (product_id, locale);

/*
Statement 23
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_translations" ADD CONSTRAINT "product_translations_pkey" PRIMARY KEY USING INDEX "product_translations_pkey";

/*
Statement 24
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY product_translations_search_trgm_idx ON public.product_translations USING gin (search_name gin_trgm_ops);

/*
Statement 25
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."products" (
	"brand_id" uuid NOT NULL,
	"category_id" uuid NOT NULL,
	"id" uuid NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"listing_price" bigint,
	"version" integer DEFAULT 0 NOT NULL,
	"age_min_months" smallint DEFAULT 0 NOT NULL,
	"age_max_months" smallint DEFAULT 32767 NOT NULL,
	"is_vietnamese" boolean DEFAULT false NOT NULL,
	"is_organic" boolean DEFAULT false NOT NULL,
	"is_bpa_free" boolean DEFAULT false NOT NULL,
	"promotion_restricted" boolean DEFAULT false NOT NULL,
	"status" text COLLATE "pg_catalog"."default" DEFAULT 'DRAFT'::text NOT NULL,
	"attributes" jsonb DEFAULT '{}'::jsonb NOT NULL,
	"audience" text COLLATE "pg_catalog"."default" DEFAULT 'BABY'::text NOT NULL,
	"category_path" uuid[] NOT NULL
);

/*
Statement 26
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."products" ADD CONSTRAINT "products_active_priced_check" CHECK(((status <> 'ACTIVE'::text) OR (listing_price IS NOT NULL)));

/*
Statement 27
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."products" ADD CONSTRAINT "products_age_min_months_check" CHECK((age_min_months >= 0));

/*
Statement 28
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."products" ADD CONSTRAINT "products_age_range_check" CHECK((age_max_months > age_min_months));

/*
Statement 29
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."products" ADD CONSTRAINT "products_audience_check" CHECK((audience = ANY (ARRAY['BABY'::text, 'MOTHER'::text, 'PREGNANCY'::text])));

/*
Statement 30
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."products" ADD CONSTRAINT "products_listing_price_check" CHECK((listing_price > 0));

/*
Statement 31
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."products" ADD CONSTRAINT "products_status_check" CHECK((status = ANY (ARRAY['DRAFT'::text, 'ACTIVE'::text, 'ARCHIVED'::text])));

/*
Statement 32
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."products" ADD CONSTRAINT "products_brand_id_fkey" FOREIGN KEY (brand_id) REFERENCES brands(id) NOT VALID;

/*
Statement 33
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."products" VALIDATE CONSTRAINT "products_brand_id_fkey";

/*
Statement 34
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."products" ADD CONSTRAINT "products_category_id_fkey" FOREIGN KEY (category_id) REFERENCES categories(id) NOT VALID;

/*
Statement 35
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."products" VALIDATE CONSTRAINT "products_category_id_fkey";

/*
Statement 36
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY products_pkey ON public.products USING btree (id);

/*
Statement 37
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."products" ADD CONSTRAINT "products_pkey" PRIMARY KEY USING INDEX "products_pkey";

/*
Statement 38
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY products_brand_id_idx ON public.products USING btree (brand_id);

/*
Statement 39
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY products_category_path_idx ON public.products USING gin (category_path) WHERE (status = 'ACTIVE'::text);

/*
Statement 40
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY products_category_price_idx ON public.products USING btree (category_id, listing_price, id) WHERE (status = 'ACTIVE'::text);

/*
Statement 41
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_translations" ADD CONSTRAINT "product_translations_product_id_fkey" FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE NOT VALID;

/*
Statement 42
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."product_translations" VALIDATE CONSTRAINT "product_translations_product_id_fkey";

-- +goose Down
-- Hand-written: pg-schema-diff drops f_unaccent before product_translations, whose generated
-- search_name column depends on it (SQLSTATE 2BP01). Dependents first.
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."product_translations";
DROP TABLE "public"."products";
DROP TABLE "public"."categories";
DROP TABLE "public"."brands";
DROP FUNCTION "public"."f_unaccent"(text);
DROP EXTENSION "unaccent";
DROP EXTENSION "pg_trgm";
