package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/model"
)

const maxTags = 10

// AdminStore is the staff side of the database (repository.Admin). A write is one transaction with its audit row.
type AdminStore interface {
	CreateAuthor(ctx context.Context, actor uuid.UUID, a model.Author) (model.Author, error)
	ListAuthors(ctx context.Context) ([]model.Author, error)
	CreateTag(ctx context.Context, actor uuid.UUID, t model.Tag) (model.Tag, error)
	ListTags(ctx context.Context) ([]model.Tag, error)
	CreateArticle(ctx context.Context, actor uuid.UUID, authorID string, readMinutes int32, tagIDs []string, trs map[string]model.Translation) (model.AdminArticle, error)
	UpdateArticle(ctx context.Context, actor uuid.UUID, id string, version int32, e model.ArticleEdit) (model.AdminArticle, error)
	SetArticleStatus(ctx context.Context, actor uuid.UUID, id string, version int32, to string) (model.AdminArticle, error)
	GetArticle(ctx context.Context, id string) (model.AdminArticle, error)
	ListArticles(ctx context.Context, status, token string) ([]model.AdminArticle, string, error)
}

// Admin is what an editor may do. It checks what the database cannot say in a message the editor can act on; the
// database's own CHECKs stay the last net (a body over 64 KiB is refused there).
type Admin struct{ store AdminStore }

// NewAdmin returns the use cases over the store.
func NewAdmin(store AdminStore) *Admin { return &Admin{store: store} }

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: %s", model.ErrInvalidArgument, fmt.Sprintf(format, a...))
}

func validID(what, id string) error {
	if uuid.Validate(id) != nil {
		return bad("%s is not an id", what)
	}
	return nil
}

// byLocale checks a map of texts by locale: only vi and en, each 1-100 characters, and vi when it is needed.
func byLocale(what string, m map[string]string, needVI bool) error {
	if _, ok := m["vi"]; needVI && !ok {
		return bad("%s needs vi", what)
	}
	for l, v := range m {
		if validLocale(l) != nil || utf8.RuneCountInString(v) < 1 || utf8.RuneCountInString(v) > 100 {
			return bad("%s %q must be 1-100 characters, in vi or en", what, l)
		}
	}
	return nil
}

func checkTranslation(locale string, t model.Translation) error {
	switch {
	case validLocale(locale) != nil:
		return bad("locale %q", locale)
	case utf8.RuneCountInString(t.Title) < 1 || utf8.RuneCountInString(t.Title) > 200:
		return bad("title must be 1-200 characters")
	case utf8.RuneCountInString(t.Excerpt) > 500:
		return bad("excerpt must be at most 500 characters")
	case !model.ValidSlug(t.Slug):
		return bad("slug must be lowercase letters and digits with single hyphens, at most 200 characters")
	case len(t.Blocks) == 0:
		return bad("an article needs at least one block")
	}
	for _, b := range t.Blocks {
		switch {
		case b.Type == "list" && len(b.Items) > 0:
		case b.Type != "list" && slices.Contains([]string{"heading", "text", "quote"}, b.Type) && strings.TrimSpace(b.Text) != "":
		default:
			return bad("a %q block needs its text (a list, its items)", b.Type)
		}
	}
	return nil
}

func checkTranslations(trs map[string]model.Translation, needVI bool) error {
	if _, ok := trs["vi"]; needVI && !ok {
		return bad("the vi translation is required")
	}
	for l, t := range trs {
		if err := checkTranslation(l, t); err != nil {
			return err
		}
	}
	return nil
}

func checkTags(ids []string) error {
	if len(ids) > maxTags {
		return bad("at most %d tags", maxTags)
	}
	for i, id := range ids {
		if err := validID("a tag", id); err != nil || slices.Contains(ids[:i], id) {
			return bad("tags must be distinct ids")
		}
	}
	return nil
}

func checkMinutes(m int32) error {
	if m < 1 || m > 120 {
		return bad("read minutes must be 1-120")
	}
	return nil
}

// CreateAuthor adds an author.
func (a *Admin) CreateAuthor(ctx context.Context, actor uuid.UUID, au model.Author) (model.Author, error) {
	if n := utf8.RuneCountInString(au.Name); n < 1 || n > 100 {
		return model.Author{}, bad("name must be 1-100 characters")
	}
	if err := byLocale("role", au.Role, false); err != nil {
		return model.Author{}, err
	}
	return a.store.CreateAuthor(ctx, actor, au)
}

// ListAuthors returns the authors by name.
func (a *Admin) ListAuthors(ctx context.Context) ([]model.Author, error) {
	return a.store.ListAuthors(ctx)
}

// CreateTag adds a tag; its slug never changes.
func (a *Admin) CreateTag(ctx context.Context, actor uuid.UUID, t model.Tag) (model.Tag, error) {
	if !model.ValidSlug(t.Slug) {
		return model.Tag{}, bad("slug must be lowercase letters and digits with single hyphens, at most 200 characters")
	}
	if err := byLocale("names", t.Names, true); err != nil {
		return model.Tag{}, err
	}
	return a.store.CreateTag(ctx, actor, t)
}

// ListTags returns the tags by slug.
func (a *Admin) ListTags(ctx context.Context) ([]model.Tag, error) { return a.store.ListTags(ctx) }

// CreateArticle creates a DRAFT. Every article has a vi translation: this requires it and none is ever deleted.
func (a *Admin) CreateArticle(ctx context.Context, actor uuid.UUID, authorID string, readMinutes int32, tagIDs []string, trs map[string]model.Translation) (model.AdminArticle, error) {
	for _, err := range []error{validID("author", authorID), checkMinutes(readMinutes), checkTags(tagIDs), checkTranslations(trs, true)} {
		if err != nil {
			return model.AdminArticle{}, err
		}
	}
	return a.store.CreateArticle(ctx, actor, authorID, readMinutes, tagIDs, trs)
}

// UpdateArticle changes what e holds, if the article is still at version.
func (a *Admin) UpdateArticle(ctx context.Context, actor uuid.UUID, id string, version int32, e model.ArticleEdit) (model.AdminArticle, error) {
	errs := []error{validID("article", id), checkTranslations(e.Translations, false)}
	if version < 0 {
		errs = append(errs, bad("version must not be negative"))
	}
	if e.AuthorID != nil {
		errs = append(errs, validID("author", *e.AuthorID))
	}
	if e.ReadMinutes != nil {
		errs = append(errs, checkMinutes(*e.ReadMinutes))
	}
	if e.TagIDs != nil {
		errs = append(errs, checkTags(*e.TagIDs))
	}
	for _, err := range errs {
		if err != nil {
			return model.AdminArticle{}, err
		}
	}
	return a.store.UpdateArticle(ctx, actor, id, version, e)
}

// SetArticleStatus publishes, archives or reverts an article.
func (a *Admin) SetArticleStatus(ctx context.Context, actor uuid.UUID, id string, version int32, to string) (model.AdminArticle, error) {
	if err := validID("article", id); err != nil {
		return model.AdminArticle{}, err
	}
	if !slices.Contains([]string{model.Draft, model.Published, model.Archived}, to) || version < 0 {
		return model.AdminArticle{}, bad("status must be DRAFT, PUBLISHED or ARCHIVED, version not negative")
	}
	return a.store.SetArticleStatus(ctx, actor, id, version, to)
}

// GetArticle returns an article in any status with every translation.
func (a *Admin) GetArticle(ctx context.Context, id string) (model.AdminArticle, error) {
	if err := validID("article", id); err != nil {
		return model.AdminArticle{}, model.ErrNotFound // no article has such an id
	}
	return a.store.GetArticle(ctx, id)
}

// ListArticles returns a page of the most recently changed, optionally of one status.
func (a *Admin) ListArticles(ctx context.Context, status, token string) ([]model.AdminArticle, string, error) {
	if status != "" && !slices.Contains([]string{model.Draft, model.Published, model.Archived}, status) {
		return nil, "", bad("status %q", status)
	}
	return a.store.ListArticles(ctx, status, token)
}
