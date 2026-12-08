package repository_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/model"
)

func tr(slug string) model.Translation {
	return model.Translation{Title: "t " + slug, Slug: slug, Excerpt: "e", Blocks: []model.Block{{Type: "text", Text: "x"}}}
}

func (f *fx) count(sql string, args ...any) (n int) {
	f.t.Helper()
	if err := f.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// An article written by the editor is a draft nobody can read, is read after it is published, keeps its old links when its slug
// changes, and keeps its first publication date when it is withdrawn and published again; every write leaves an audit row.
func TestAnArticleGoesFromDraftToPublishedAndKeepsItsOldLinks(t *testing.T) {
	f := newFx(t)
	ctx, actor := context.Background(), uuid.New()
	a, err := f.admin.CreateArticle(ctx, actor, f.author, 5, nil, map[string]model.Translation{"vi": tr("an-dam"), "en": tr("weaning")})
	if err != nil || a.Status != model.Draft || a.Version != 0 || len(a.Translations) != 2 || a.PublishedAt != nil {
		t.Fatalf("%+v, %v", a, err)
	}
	if _, err := f.repo.BySlug(ctx, "an-dam", "vi"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("a draft must not be public: %v", err)
	}
	if a, err = f.admin.SetArticleStatus(ctx, actor, a.ID, 0, model.Published); err != nil || a.Version != 1 || a.PublishedAt == nil {
		t.Fatalf("%+v, %v", a, err)
	}
	first := *a.PublishedAt
	if got, err := f.repo.BySlug(ctx, "an-dam", "vi"); err != nil || got.ID != a.ID {
		t.Fatalf("a published article is public: %v", err)
	}

	// Renamed: the new slug answers, and the old link still finds the article. The en text is left alone.
	if a, err = f.admin.UpdateArticle(ctx, actor, a.ID, 1, model.ArticleEdit{Translations: map[string]model.Translation{"vi": tr("an-dam-cho-be")}}); err != nil {
		t.Fatal(err)
	}
	if got, err := f.repo.BySlug(ctx, "an-dam", "vi"); err != nil || got.Slug != "an-dam-cho-be" {
		t.Errorf("the old slug must still find the article, now named %v: %v", got.Slug, err)
	}
	if len(a.OldSlugs) != 1 || a.OldSlugs[0].Slug != "an-dam" || a.Translations["en"].Slug != "weaning" {
		t.Errorf("%+v", a)
	}
	// Back to the old slug: it is current again, no longer history.
	if a, err = f.admin.UpdateArticle(ctx, actor, a.ID, 2, model.ArticleEdit{Translations: map[string]model.Translation{"vi": tr("an-dam")}}); err != nil || len(a.OldSlugs) != 1 || a.OldSlugs[0].Slug != "an-dam-cho-be" {
		t.Fatalf("%+v, %v", a, err)
	}

	// Withdrawn and published again: the first date stays.
	for _, to := range []string{model.Draft, model.Published} {
		if a, err = f.admin.SetArticleStatus(ctx, actor, a.ID, a.Version, to); err != nil {
			t.Fatal(err)
		}
	}
	if !a.PublishedAt.Equal(first) {
		t.Errorf("published_at %v, want the first publication %v", a.PublishedAt, first)
	}
	if n := f.count(`SELECT count(*) FROM admin_audit_log WHERE entity_id = $1 AND actor_user_id = $2`, a.ID, actor); n != 6 {
		t.Errorf("%d audit rows, want 6 (create, publish, 2 updates, draft, publish)", n)
	}
	if n := f.count(`SELECT count(*) FROM admin_audit_log WHERE after::text LIKE '%t an-dam%' OR before::text LIKE '%t an-dam%'`); n != 0 {
		t.Error("the article's text must not be in the audit log")
	}
}

// A refused write changes nothing: not the version, not the audit log, not the slugs.
func TestARefusedWriteLeavesNothingBehind(t *testing.T) {
	f := newFx(t)
	ctx, actor := context.Background(), uuid.New()
	a, err := f.admin.CreateArticle(ctx, actor, f.author, 5, nil, map[string]model.Translation{"vi": tr("an-dam")})
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.admin.CreateArticle(ctx, actor, f.author, 5, nil, map[string]model.Translation{"vi": tr("sua")})
	if err != nil {
		t.Fatal(err)
	}
	// a's own slug, in another locale, and its old slug after it is renamed, are taken for every other article.
	if _, err := f.admin.UpdateArticle(ctx, actor, a.ID, 0, model.ArticleEdit{Translations: map[string]model.Translation{"vi": tr("an-dam-moi")}}); err != nil {
		t.Fatal(err)
	}
	audit := f.count(`SELECT count(*) FROM admin_audit_log`)
	for name, slug := range map[string]string{"a current slug in another locale": "an-dam-moi", "an old slug": "an-dam"} {
		if _, err := f.admin.UpdateArticle(ctx, actor, b.ID, 0, model.ArticleEdit{Translations: map[string]model.Translation{"en": tr(slug)}}); !errors.Is(err, model.ErrSlugTaken) {
			t.Errorf("%s: %v, want SLUG_TAKEN", name, err)
		}
	}
	if _, err := f.admin.CreateArticle(ctx, actor, f.author, 5, nil, map[string]model.Translation{"vi": tr("an-dam")}); !errors.Is(err, model.ErrSlugTaken) {
		t.Errorf("a new article with an old slug: %v, want SLUG_TAKEN", err)
	}
	if _, err := f.admin.UpdateArticle(ctx, actor, a.ID, 0, model.ArticleEdit{}); !errors.Is(err, model.ErrVersionConflict) {
		t.Errorf("a stale version: %v, want VERSION_CONFLICT", err)
	}
	if _, err := f.admin.SetArticleStatus(ctx, actor, uuid.NewString(), 0, model.Published); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("an unknown article: %v, want NOT_FOUND", err)
	}
	if _, err := f.admin.SetArticleStatus(ctx, actor, b.ID, 0, model.Archived); !errors.Is(err, model.ErrInvalidTransition) {
		t.Errorf("DRAFT to ARCHIVED: %v, want INVALID_TRANSITION", err)
	}
	if got, _ := f.admin.GetArticle(ctx, b.ID); got.Version != 0 {
		t.Errorf("b is at version %d, want 0: the refused status change must roll its bump back", got.Version)
	}
	if n := f.count(`SELECT count(*) FROM admin_audit_log`); n != audit {
		t.Errorf("%d audit rows, want %d: a refused write leaves no row", n, audit)
	}
}

// What the database refuses reaches the editor as a mistake of the input, not as a crash: a body that is over 64 KiB as jsonb
// counts it (Go's JSON is shorter), an author or a tag that does not exist.
func TestWhatTheDatabaseRefusesIsTheEditorsMistake(t *testing.T) {
	f := newFx(t)
	ctx, actor := context.Background(), uuid.New()
	big := tr("an-dam")
	big.Blocks = []model.Block{{Type: "text", Text: strings.Repeat("x", 70000)}}
	if _, err := f.admin.CreateArticle(ctx, actor, f.author, 5, nil, map[string]model.Translation{"vi": big}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a body over 64 KiB: %v, want INVALID_ARGUMENT", err)
	}
	if _, err := f.admin.CreateArticle(ctx, actor, uuid.NewString(), 5, nil, map[string]model.Translation{"vi": tr("a")}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("an unknown author: %v, want INVALID_ARGUMENT", err)
	}
	if _, err := f.admin.CreateArticle(ctx, actor, f.author, 5, []string{uuid.NewString()}, map[string]model.Translation{"vi": tr("a")}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("an unknown tag: %v, want INVALID_ARGUMENT", err)
	}
	if n := f.count(`SELECT count(*) FROM articles`); n != 0 {
		t.Errorf("%d articles left by refused creates", n)
	}
}

func TestAuthorsTagsAndTheArticleListAreWritten(t *testing.T) {
	f := newFx(t)
	ctx, actor := context.Background(), uuid.New()
	au, err := f.admin.CreateAuthor(ctx, actor, model.Author{Name: "Hà", Role: map[string]string{"vi": "Dược sĩ"}})
	if err != nil {
		t.Fatal(err)
	}
	tag, err := f.admin.CreateTag(ctx, actor, model.Tag{Slug: "an-dam", Names: map[string]string{"vi": "Ăn dặm"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.admin.CreateTag(ctx, actor, model.Tag{Slug: "an-dam", Names: map[string]string{"vi": "x"}}); !errors.Is(err, model.ErrSlugTaken) {
		t.Errorf("the same tag slug: %v, want SLUG_TAKEN", err)
	}
	if as, err := f.admin.ListAuthors(ctx); err != nil || len(as) != 2 || as[1].Name != "Hà" || as[1].Role["vi"] != "Dược sĩ" { // the fixture's Bác sĩ A sorts first
		t.Errorf("%+v, %v", as, err)
	}
	if ts, err := f.admin.ListTags(ctx); err != nil || len(ts) != 1 || ts[0].Names["vi"] != "Ăn dặm" {
		t.Errorf("%+v, %v", ts, err)
	}
	if n := f.count(`SELECT count(*) FROM admin_audit_log WHERE action IN ('author.create','tag.create') AND after::text LIKE '%Hà%'`); n != 0 {
		t.Error("an author's name is personal data and stays out of the audit log")
	}
	a, err := f.admin.CreateArticle(ctx, actor, au.ID, 5, []string{tag.ID}, map[string]model.Translation{"vi": tr("a")})
	if err != nil || len(a.TagIDs) != 1 {
		t.Fatalf("%+v, %v", a, err)
	}
	none := []string{}
	if a, err = f.admin.UpdateArticle(ctx, actor, a.ID, 0, model.ArticleEdit{TagIDs: &none}); err != nil || len(a.TagIDs) != 0 {
		t.Errorf("set and empty removes the tags: %+v, %v", a, err)
	}
	b, _ := f.admin.CreateArticle(ctx, actor, au.ID, 5, nil, map[string]model.Translation{"vi": tr("b")})
	page, next, err := f.admin.ListArticles(ctx, "", "")
	if err != nil || len(page) != 2 || page[0].ID != b.ID || page[0].Translations["vi"].Slug != "b" || len(page[0].Translations["vi"].Blocks) != 0 || next != "" {
		t.Errorf("the most recently changed first, without bodies: %+v %q %v", page, next, err)
	}
	if page, _, err := f.admin.ListArticles(ctx, model.Published, ""); err != nil || len(page) != 0 {
		t.Errorf("%+v, %v", page, err)
	}
	if _, _, err := f.admin.ListArticles(ctx, "", "garbage"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a bad token: %v", err)
	}
}

// Editors writing one slug at once, in different locales (the unique index of (locale, slug) cannot see that): the slug lock lets
// exactly one article hold it, and the others are told SLUG_TAKEN.
func TestWritersOfOneSlugInDifferentLocalesAtOnceHaveExactlyOneWinner(t *testing.T) {
	f := newFx(t)
	ctx, actor := context.Background(), uuid.New()
	errs := make(chan error, 16)
	for i := range 16 {
		go func() {
			trs := map[string]model.Translation{"vi": tr("x")}
			if i%2 == 1 {
				trs = map[string]model.Translation{"vi": tr(fmt.Sprint("v", i)), "en": tr("x")}
			}
			_, err := f.admin.CreateArticle(ctx, actor, f.author, 5, nil, trs)
			errs <- err
		}()
	}
	for range 16 {
		if err := <-errs; err != nil && !errors.Is(err, model.ErrSlugTaken) {
			t.Errorf("a loser must be told SLUG_TAKEN: %v", err)
		}
	}
	if n := f.count(`SELECT count(DISTINCT article_id) FROM article_translations WHERE slug = 'x'`); n != 1 {
		t.Errorf("%d articles hold the slug, want 1", n)
	}
}
