package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/migrations"
)

type fx struct {
	t      *testing.T
	exec   func(sql string, args ...any)
	repo   *repository.Articles
	admin  *repository.Admin
	pool   *pgxpool.Pool
	author string
}

func newFx(t *testing.T) *fx {
	t.Helper()
	ctx := context.Background()
	pool, err := postgres.Open(ctx, pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", "content", migrations.FS), postgres.Options{MaxConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := &fx{t: t, repo: repository.NewArticles(pool), admin: repository.NewAdmin(pool), pool: pool, author: uuid.NewString()}
	f.exec = func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	f.exec(`INSERT INTO authors (id, name, role) VALUES ($1, 'Bác sĩ A', '{"vi":"Bác sĩ nhi","en":"Paediatrician"}')`, f.author)
	return f
}

// article inserts an article; slugs maps a locale to its slug and each translation's title is "<locale> <slug>".
func (f *fx) article(status string, at time.Time, slugs map[string]string) string {
	id := uuid.NewString()
	var published any
	if status == "PUBLISHED" {
		published = at
	}
	f.exec(`INSERT INTO articles (id, author_id, status, read_minutes, published_at) VALUES ($1, $2, $3, 4, $4)`, id, f.author, status, published)
	for locale, slug := range slugs {
		f.exec(`INSERT INTO article_translations (article_id, locale, title, slug, excerpt, body) VALUES ($1, $2, $3, $4, 'tóm tắt',
		        '[{"type":"heading","text":"h"},{"type":"video","text":"?"},{"type":"list","items":[{"title":"a","text":"b"}]}]')`, id, locale, locale+" "+slug, slug)
	}
	return id
}

func TestAnArticleIsFoundBySlugInAnyLocaleOrRenamedAndFallsBackToVietnamese(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	id := f.article("PUBLISHED", time.Now(), map[string]string{"vi": "an-dam", "en": "weaning"})
	f.exec(`INSERT INTO article_slug_history (locale, old_slug, article_id) VALUES ('vi', 'cu', $1)`, id)
	viOnly := f.article("PUBLISHED", time.Now(), map[string]string{"vi": "chi-co-tieng-viet"})
	f.exec(`INSERT INTO tags (id, slug, names) VALUES ($1, 'b-tag', '{"vi":"B","en":"B en"}'), ($2, 'a-tag', '{"vi":"A"}')`, uuid.NewString(), uuid.NewString())
	f.exec(`INSERT INTO article_tags SELECT $1, id FROM tags`, id)

	for _, tc := range []struct{ name, slug, locale, wantSlug, wantLocale string }{
		{"its slug in the locale asked", "weaning", "en", "weaning", "en"},
		{"another locale's slug", "an-dam", "en", "weaning", "en"},
		{"the slug of the locale asked for vi", "weaning", "vi", "an-dam", "vi"},
		{"a renamed slug", "cu", "vi", "an-dam", "vi"},
	} {
		a, err := f.repo.BySlug(ctx, tc.slug, tc.locale)
		if err != nil || a.ID != id || a.Slug != tc.wantSlug || a.Locale != tc.wantLocale {
			t.Errorf("%s: %+v, %v; want %s in %s", tc.name, a, err, tc.wantSlug, tc.wantLocale)
		}
	}
	a, _ := f.repo.BySlug(ctx, "weaning", "en")
	if a.AuthorRole != "Paediatrician" || a.TagSlug != "a-tag" || a.TagName != "A" || len(a.Slugs) != 2 || a.ReadMinutes != 4 {
		t.Errorf("author, first tag by slug (name falls back to vi), slugs: %+v", a)
	}
	if len(a.Blocks) != 2 || a.Blocks[0].Type != "heading" || a.Blocks[1].Items[0].Title != "a" {
		t.Errorf("blocks %+v: the one of an unknown type must be dropped, not the page", a.Blocks)
	}
	if got, err := f.repo.BySlug(ctx, "chi-co-tieng-viet", "en"); err != nil || got.ID != viOnly || got.Locale != "vi" || got.Title != "vi chi-co-tieng-viet" {
		t.Errorf("no English translation: %+v, %v; want the Vietnamese one", got, err)
	}
}

func TestOnlyPublishedArticlesAreFoundAndListedNewestFirstWithoutGapsOrRepeats(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	draft := f.article("DRAFT", time.Time{}, map[string]string{"vi": "nhap"})
	f.exec(`UPDATE articles SET status = 'ARCHIVED', published_at = now() WHERE id = $1`, f.article("DRAFT", time.Time{}, map[string]string{"vi": "luu-tru"}))
	for _, slug := range []string{"nhap", "luu-tru", "khong-co"} {
		if _, err := f.repo.BySlug(ctx, slug, "vi"); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s: %v, want not found", slug, err)
		}
	}
	at, want := time.Now().Truncate(time.Microsecond), map[string]bool{}
	for range 25 { // the same published_at: only the id keeps the order
		want[f.article("PUBLISHED", at, map[string]string{"vi": "bai-" + uuid.NewString()[:8]})] = true
	}
	seen, token, pages := map[string]bool{}, "", 0
	for {
		got, next, err := f.repo.List(ctx, "en", 12, token)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range got {
			if seen[a.ID] || !want[a.ID] || a.ID == draft || len(a.Blocks) != 0 || a.Locale != "vi" {
				t.Fatalf("article %+v: repeated, unpublished, with a body, or not in vi", a)
			}
			seen[a.ID] = true
		}
		pages++
		if token = next; token == "" {
			break
		}
	}
	if len(seen) != 25 || pages != 3 {
		t.Errorf("%d articles in %d pages, want 25 in 3", len(seen), pages)
	}
	if _, _, err := f.repo.List(ctx, "vi", 12, "not-a-token"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a bad token: %v", err)
	}
}
