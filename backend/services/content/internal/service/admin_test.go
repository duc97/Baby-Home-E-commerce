package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/service"
)

// spyStore counts the writes that reach the database; the methods a test does not call are the embedded nil interface's.
type spyStore struct {
	service.AdminStore
	writes int
}

func (s *spyStore) CreateAuthor(context.Context, uuid.UUID, model.Author) (model.Author, error) {
	s.writes++
	return model.Author{}, nil
}
func (s *spyStore) CreateTag(context.Context, uuid.UUID, model.Tag) (model.Tag, error) {
	s.writes++
	return model.Tag{}, nil
}
func (s *spyStore) CreateArticle(context.Context, uuid.UUID, string, int32, []string, map[string]model.Translation) (model.AdminArticle, error) {
	s.writes++
	return model.AdminArticle{}, nil
}
func (s *spyStore) UpdateArticle(context.Context, uuid.UUID, string, int32, model.ArticleEdit) (model.AdminArticle, error) {
	s.writes++
	return model.AdminArticle{}, nil
}
func (s *spyStore) SetArticleStatus(context.Context, uuid.UUID, string, int32, string) (model.AdminArticle, error) {
	s.writes++
	return model.AdminArticle{}, nil
}

func good() model.Translation {
	return model.Translation{Title: "Ăn dặm", Slug: "an-dam", Excerpt: "e", Blocks: []model.Block{{Type: "text", Text: "t"}}}
}

func TestAnEditorsInputIsCheckedBeforeTheDatabaseIsAsked(t *testing.T) {
	ctx, store, act, id := context.Background(), &spyStore{}, uuid.New(), uuid.NewString()
	a := service.NewAdmin(store)
	with := func(f func(*model.Translation)) map[string]model.Translation {
		t := good()
		f(&t)
		return map[string]model.Translation{"vi": t}
	}
	create := func(minutes int32, tags []string, trs map[string]model.Translation) error {
		_, err := a.CreateArticle(ctx, act, id, minutes, tags, trs)
		return err
	}
	for name, err := range map[string]error{
		"no vi":                      create(5, nil, map[string]model.Translation{"en": good()}),
		"locale fr":                  create(5, nil, map[string]model.Translation{"vi": good(), "fr": good()}),
		"no minutes":                 create(0, nil, with(func(*model.Translation) {})),
		"121 minutes":                create(121, nil, with(func(*model.Translation) {})),
		"empty title":                create(5, nil, with(func(t *model.Translation) { t.Title = "" })),
		"title of 201":               create(5, nil, with(func(t *model.Translation) { t.Title = strings.Repeat("a", 201) })),
		"excerpt of 501":             create(5, nil, with(func(t *model.Translation) { t.Excerpt = strings.Repeat("a", 501) })),
		"slug with a capital":        create(5, nil, with(func(t *model.Translation) { t.Slug = "An-dam" })),
		"no blocks":                  create(5, nil, with(func(t *model.Translation) { t.Blocks = nil })),
		"a block of an unknown type": create(5, nil, with(func(t *model.Translation) { t.Blocks = []model.Block{{Type: "video", Text: "x"}} })),
		"a blank text block":         create(5, nil, with(func(t *model.Translation) { t.Blocks = []model.Block{{Type: "text", Text: " "}} })),
		"a list without items":       create(5, nil, with(func(t *model.Translation) { t.Blocks = []model.Block{{Type: "list"}} })),
		"a tag that is no id":        create(5, []string{"x"}, with(func(*model.Translation) {})),
		"a tag twice":                create(5, []string{id, id}, with(func(*model.Translation) {})),
		"11 tags":                    create(5, make11(), with(func(*model.Translation) {})),
	} {
		if !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v, want INVALID_ARGUMENT", name, err)
		}
	}
	zero, long := int32(0), strings.Repeat("a", 101)
	for name, err := range map[string]error{
		"an author name of 101": func() error { _, e := a.CreateAuthor(ctx, act, model.Author{Name: long}); return e }(),
		"a role in locale fr": func() error {
			_, e := a.CreateAuthor(ctx, act, model.Author{Name: "A", Role: map[string]string{"fr": "x"}})
			return e
		}(),
		"a tag without vi": func() error {
			_, e := a.CreateTag(ctx, act, model.Tag{Slug: "t", Names: map[string]string{"en": "T"}})
			return e
		}(),
		"a tag slug with a space": func() error {
			_, e := a.CreateTag(ctx, act, model.Tag{Slug: "a b", Names: map[string]string{"vi": "T"}})
			return e
		}(),
		"an update with minutes 0": func() error {
			_, e := a.UpdateArticle(ctx, act, id, 0, model.ArticleEdit{ReadMinutes: &zero})
			return e
		}(),
		"an update of a bad id": func() error { _, e := a.UpdateArticle(ctx, act, "x", 0, model.ArticleEdit{}); return e }(),
		"a negative version":    func() error { _, e := a.SetArticleStatus(ctx, act, id, -1, model.Draft); return e }(),
		"status LIVE":           func() error { _, e := a.SetArticleStatus(ctx, act, id, 0, "LIVE"); return e }(),
	} {
		if !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v, want INVALID_ARGUMENT", name, err)
		}
	}
	if store.writes != 0 {
		t.Fatalf("%d refused writes reached the database", store.writes)
	}
	// What is right goes through, and an update may carry only the language it changes.
	if err := create(5, []string{id}, with(func(*model.Translation) {})); err != nil {
		t.Error(err)
	}
	if _, err := a.UpdateArticle(ctx, act, id, 0, model.ArticleEdit{Translations: map[string]model.Translation{"en": good()}}); err != nil {
		t.Error(err)
	}
	if _, err := a.GetArticle(ctx, "x"); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("an article that is no id: %v, want NOT_FOUND", err)
	}
}

func make11() []string {
	ids := make([]string, 11)
	for i := range ids {
		ids[i] = uuid.NewString()
	}
	return ids
}
