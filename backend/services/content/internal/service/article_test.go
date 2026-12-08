package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/service"
)

type fakeStore struct{ size, bySlug int32 }

func (f *fakeStore) BySlug(context.Context, string, string) (model.Article, error) {
	f.bySlug++
	return model.Article{}, nil
}
func (f *fakeStore) List(_ context.Context, _ string, size int32, _ string) ([]model.Article, string, error) {
	f.size = size
	return nil, "", nil
}

func TestArgumentsAreCheckedBeforeTheDatabaseIsAsked(t *testing.T) {
	ctx, store := context.Background(), &fakeStore{}
	a := service.New(store)
	long := make([]byte, 201)
	for i := range long {
		long[i] = 'a'
	}
	for name, err := range map[string]error{
		"unknown locale":  func() error { _, e := a.BySlug(ctx, "x", ""); return e }(),
		"list locale":     func() error { _, _, e := a.List(ctx, "fr", 1, ""); return e }(),
		"negative size":   func() error { _, _, e := a.List(ctx, "vi", -1, ""); return e }(),
		"page size of 51": func() error { _, _, e := a.List(ctx, "vi", 51, ""); return e }(),
	} {
		if !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v, want ErrInvalidArgument", name, err)
		}
	}
	for _, slug := range []string{"", string(long), "a\x00b", "Ăn-dặm", "a--b", "-a"} { // none can exist: not found, and the database is not asked
		if _, err := a.BySlug(ctx, slug, "vi"); !errors.Is(err, model.ErrNotFound) || store.bySlug != 0 {
			t.Errorf("slug %q: %v, want not found without a query", slug, err)
		}
	}
	if _, err := a.BySlug(ctx, "an-dam-6", "vi"); err != nil || store.bySlug != 1 {
		t.Errorf("a well-formed slug must reach the store: %v", err)
	}
	for in, want := range map[int32]int32{0: 12, 1: 1, 50: 50} {
		if _, _, err := a.List(ctx, "vi", in, ""); err != nil || store.size != want {
			t.Errorf("page size %d: asked the store for %d (%v), want %d", in, store.size, err, want)
		}
	}
}
