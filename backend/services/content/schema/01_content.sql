-- docs/database-design.html §6.2 is the source of truth: change both in the same PR.

CREATE TABLE authors (
  id   uuid PRIMARY KEY,
  name text NOT NULL CONSTRAINT authors_name_length CHECK (length(name) BETWEEN 1 AND 100),
  role jsonb NOT NULL DEFAULT '{}'                 -- {"vi": "Chuyên gia dinh dưỡng", "en": "Nutritionist"}
);

CREATE TABLE articles (
  id              uuid PRIMARY KEY,
  author_id       uuid NOT NULL REFERENCES authors(id),
  status          text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT','PUBLISHED','ARCHIVED')),
  cover_image_key text,
  read_minutes    smallint NOT NULL CHECK (read_minutes > 0),
  view_count      bigint NOT NULL DEFAULT 0,       -- đồng bộ từ bộ đếm Redis (§7.2), không UPDATE mỗi lượt xem
  version         int NOT NULL DEFAULT 0,          -- khoá lạc quan (§1)
  published_at    timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT articles_published_check CHECK (status <> 'PUBLISHED' OR published_at IS NOT NULL)
);
-- id DESC too: the keyset of the public list sorts (published_at DESC, id DESC), which (…, id) cannot serve
CREATE INDEX articles_published_idx ON articles (published_at DESC, id DESC) WHERE status = 'PUBLISHED';

CREATE TABLE article_translations (
  article_id uuid NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
  locale     text NOT NULL CHECK (locale IN ('vi','en')),
  title      text NOT NULL CHECK (length(title) <= 200),
  slug       text NOT NULL CONSTRAINT article_translations_slug_format CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND length(slug) <= 200),
  excerpt    text NOT NULL CHECK (length(excerpt) <= 500),
  -- Nội dung dạng block (heading/text/quote/list — khớp ArticleBlock của frontend): đọc cả cục → jsonb (§1)
  body       jsonb NOT NULL CHECK (jsonb_typeof(body) = 'array') CONSTRAINT article_translations_body_size CHECK (octet_length(body::text) <= 65536),
  PRIMARY KEY (article_id, locale),
  UNIQUE (locale, slug)
);

CREATE TABLE article_slug_history (
  locale     text NOT NULL,
  old_slug   text NOT NULL,
  article_id uuid NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
  PRIMARY KEY (locale, old_slug)
);

CREATE TABLE tags (
  id    uuid PRIMARY KEY,
  slug  text NOT NULL UNIQUE,
  names jsonb NOT NULL                             -- {"vi": "Ăn dặm", "en": "Weaning"}
);
CREATE TABLE article_tags (
  article_id uuid NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
  tag_id     uuid NOT NULL REFERENCES tags(id),
  PRIMARY KEY (article_id, tag_id)
);
CREATE INDEX article_tags_tag_idx ON article_tags (tag_id);
