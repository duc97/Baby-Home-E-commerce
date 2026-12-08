-- +goose NO TRANSACTION
-- +goose Up
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."article_slug_history" (
	"article_id" uuid NOT NULL,
	"locale" text COLLATE "pg_catalog"."default" NOT NULL,
	"old_slug" text COLLATE "pg_catalog"."default" NOT NULL
);

/*
Statement 1
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY article_slug_history_pkey ON public.article_slug_history USING btree (locale, old_slug);

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_slug_history" ADD CONSTRAINT "article_slug_history_pkey" PRIMARY KEY USING INDEX "article_slug_history_pkey";

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."article_tags" (
	"article_id" uuid NOT NULL,
	"tag_id" uuid NOT NULL
);

/*
Statement 4
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY article_tags_pkey ON public.article_tags USING btree (article_id, tag_id);

/*
Statement 5
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_tags" ADD CONSTRAINT "article_tags_pkey" PRIMARY KEY USING INDEX "article_tags_pkey";

/*
Statement 6
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY article_tags_tag_idx ON public.article_tags USING btree (tag_id);

/*
Statement 7
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."article_translations" (
	"article_id" uuid NOT NULL,
	"locale" text COLLATE "pg_catalog"."default" NOT NULL,
	"title" text COLLATE "pg_catalog"."default" NOT NULL,
	"slug" text COLLATE "pg_catalog"."default" NOT NULL,
	"excerpt" text COLLATE "pg_catalog"."default" NOT NULL,
	"body" jsonb NOT NULL
);

/*
Statement 8
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_translations" ADD CONSTRAINT "article_translations_body_check" CHECK((jsonb_typeof(body) = 'array'::text));

/*
Statement 9
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_translations" ADD CONSTRAINT "article_translations_body_size" CHECK((octet_length((body)::text) <= 65536));

/*
Statement 10
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_translations" ADD CONSTRAINT "article_translations_excerpt_check" CHECK((length(excerpt) <= 500));

/*
Statement 11
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_translations" ADD CONSTRAINT "article_translations_locale_check" CHECK((locale = ANY (ARRAY['vi'::text, 'en'::text])));

/*
Statement 12
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_translations" ADD CONSTRAINT "article_translations_slug_format" CHECK(((slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'::text) AND (length(slug) <= 200)));

/*
Statement 13
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_translations" ADD CONSTRAINT "article_translations_title_check" CHECK((length(title) <= 200));

/*
Statement 14
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY article_translations_locale_slug_key ON public.article_translations USING btree (locale, slug);

/*
Statement 15
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_translations" ADD CONSTRAINT "article_translations_locale_slug_key" UNIQUE USING INDEX "article_translations_locale_slug_key";

/*
Statement 16
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY article_translations_pkey ON public.article_translations USING btree (article_id, locale);

/*
Statement 17
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_translations" ADD CONSTRAINT "article_translations_pkey" PRIMARY KEY USING INDEX "article_translations_pkey";

/*
Statement 18
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."articles" (
	"id" uuid NOT NULL,
	"author_id" uuid NOT NULL,
	"view_count" bigint DEFAULT 0 NOT NULL,
	"published_at" timestamp with time zone,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"version" integer DEFAULT 0 NOT NULL,
	"read_minutes" smallint NOT NULL,
	"status" text COLLATE "pg_catalog"."default" DEFAULT 'DRAFT'::text NOT NULL,
	"cover_image_key" text COLLATE "pg_catalog"."default"
);

/*
Statement 19
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."articles" ADD CONSTRAINT "articles_published_check" CHECK(((status <> 'PUBLISHED'::text) OR (published_at IS NOT NULL)));

/*
Statement 20
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."articles" ADD CONSTRAINT "articles_read_minutes_check" CHECK((read_minutes > 0));

/*
Statement 21
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."articles" ADD CONSTRAINT "articles_status_check" CHECK((status = ANY (ARRAY['DRAFT'::text, 'PUBLISHED'::text, 'ARCHIVED'::text])));

/*
Statement 22
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY articles_pkey ON public.articles USING btree (id);

/*
Statement 23
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."articles" ADD CONSTRAINT "articles_pkey" PRIMARY KEY USING INDEX "articles_pkey";

/*
Statement 24
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE INDEX CONCURRENTLY articles_published_idx ON public.articles USING btree (published_at DESC, id DESC) WHERE (status = 'PUBLISHED'::text);

/*
Statement 25
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_slug_history" ADD CONSTRAINT "article_slug_history_article_id_fkey" FOREIGN KEY (article_id) REFERENCES articles(id) ON DELETE CASCADE NOT VALID;

/*
Statement 26
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_slug_history" VALIDATE CONSTRAINT "article_slug_history_article_id_fkey";

/*
Statement 27
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_tags" ADD CONSTRAINT "article_tags_article_id_fkey" FOREIGN KEY (article_id) REFERENCES articles(id) ON DELETE CASCADE NOT VALID;

/*
Statement 28
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_tags" VALIDATE CONSTRAINT "article_tags_article_id_fkey";

/*
Statement 29
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_translations" ADD CONSTRAINT "article_translations_article_id_fkey" FOREIGN KEY (article_id) REFERENCES articles(id) ON DELETE CASCADE NOT VALID;

/*
Statement 30
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_translations" VALIDATE CONSTRAINT "article_translations_article_id_fkey";

/*
Statement 31
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."authors" (
	"id" uuid NOT NULL,
	"name" text COLLATE "pg_catalog"."default" NOT NULL,
	"role" jsonb DEFAULT '{}'::jsonb NOT NULL
);

/*
Statement 32
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."authors" ADD CONSTRAINT "authors_name_length" CHECK(((length(name) >= 1) AND (length(name) <= 100)));

/*
Statement 33
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY authors_pkey ON public.authors USING btree (id);

/*
Statement 34
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."authors" ADD CONSTRAINT "authors_pkey" PRIMARY KEY USING INDEX "authors_pkey";

/*
Statement 35
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."articles" ADD CONSTRAINT "articles_author_id_fkey" FOREIGN KEY (author_id) REFERENCES authors(id) NOT VALID;

/*
Statement 36
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."articles" VALIDATE CONSTRAINT "articles_author_id_fkey";

/*
Statement 37
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
CREATE TABLE "public"."tags" (
	"id" uuid NOT NULL,
	"slug" text COLLATE "pg_catalog"."default" NOT NULL,
	"names" jsonb NOT NULL
);

/*
Statement 38
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY tags_pkey ON public.tags USING btree (id);

/*
Statement 39
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."tags" ADD CONSTRAINT "tags_pkey" PRIMARY KEY USING INDEX "tags_pkey";

/*
Statement 40
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
CREATE UNIQUE INDEX CONCURRENTLY tags_slug_key ON public.tags USING btree (slug);

/*
Statement 41
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."tags" ADD CONSTRAINT "tags_slug_key" UNIQUE USING INDEX "tags_slug_key";

/*
Statement 42
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_tags" ADD CONSTRAINT "article_tags_tag_id_fkey" FOREIGN KEY (tag_id) REFERENCES tags(id) NOT VALID;

/*
Statement 43
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_tags" VALIDATE CONSTRAINT "article_tags_tag_id_fkey";

-- +goose Down
/*
Statement 0
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_slug_history" DROP CONSTRAINT "article_slug_history_article_id_fkey";

/*
Statement 1
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_tags" DROP CONSTRAINT "article_tags_article_id_fkey";

/*
Statement 2
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_tags" DROP CONSTRAINT "article_tags_tag_id_fkey";

/*
Statement 3
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."article_translations" DROP CONSTRAINT "article_translations_article_id_fkey";

/*
Statement 4
*/
SET SESSION statement_timeout = 3000;
SET SESSION lock_timeout = 3000;
ALTER TABLE "public"."articles" DROP CONSTRAINT "articles_author_id_fkey";

/*
Statement 5
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."article_slug_history";

/*
Statement 6
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."article_tags";

/*
Statement 7
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."article_translations";

/*
Statement 8
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."articles";

/*
Statement 9
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."authors";

/*
Statement 10
  - DELETES_DATA: Deletes all rows in the table (and the table itself)
*/
SET SESSION statement_timeout = 1200000;
SET SESSION lock_timeout = 3000;
DROP TABLE "public"."tags";
