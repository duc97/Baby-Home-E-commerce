package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/repository/sqlcdb"
)

// lockArticleSlugs serialises every transaction that writes an article slug: "this slug is free" must hold until the
// writer commits, whichever locale or article. It is taken first, before the article's row lock.
const lockArticleSlugs int64 = 2026111001

const adminPage = 50

// Admin is the staff side of the database. Every write is one transaction with its audit row.
type Admin struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

// NewAdmin uses the pool.
func NewAdmin(pool *pgxpool.Pool) *Admin { return &Admin{pool: pool, q: sqlcdb.New(pool)} }

func newID() string { return uuid.Must(uuid.NewV7()).String() }

// tx runs fn in a transaction; lock: fn writes a slug, so the slug lock is taken first.
func (r *Admin) tx(ctx context.Context, lock bool, fn func(q *sqlcdb.Queries, tx pgx.Tx) error) error {
	return writeError(pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if lock {
			if err := q.AdvisoryXactLock(ctx, lockArticleSlugs); err != nil {
				return fmt.Errorf("lock slugs: %w", err)
			}
		}
		return fn(q, tx)
	}))
}

// writeError maps what Postgres refuses to the editor's reasons.
func writeError(err error) error {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) {
		return err
	}
	switch {
	case pe.Code == "23505" && (pe.ConstraintName == "article_translations_locale_slug_key" || pe.ConstraintName == "article_slug_history_pkey" || pe.ConstraintName == "tags_slug_key"):
		return model.ErrSlugTaken
	case pe.Code == "23503" || pe.Code == "23514": // an author or tag that does not exist, a CHECK (a body over 64 KiB, as jsonb counts it)
		return fmt.Errorf("%w: %s", model.ErrInvalidArgument, pe.ConstraintName)
	}
	return err
}

// record appends the audit row. before and after hold ids, enums and slugs only: never an author's name or an article's text.
func record(ctx context.Context, tx pgx.Tx, actor uuid.UUID, action, entityType, id string, before, after map[string]any) error {
	e := audit.Entry{Actor: actor, Action: action, EntityType: entityType, EntityID: id}
	var err error
	if before != nil {
		if e.Before, err = json.Marshal(before); err != nil {
			return err
		}
	}
	if after != nil {
		if e.After, err = json.Marshal(after); err != nil {
			return err
		}
	}
	return audit.Append(ctx, tx, e)
}

// bump is the start of every article write after the create: it locks the article, checks the version the editor read and
// bumps it, in one statement. It returns the article's columns as they were.
func bump(ctx context.Context, q *sqlcdb.Queries, id string, version int32) (sqlcdb.BumpArticleRow, error) {
	row, err := q.BumpArticle(ctx, sqlcdb.BumpArticleParams{ID: id, Version: version})
	if !errors.Is(err, pgx.ErrNoRows) {
		return row, err
	}
	if ok, err := q.ArticleExists(ctx, id); err != nil {
		return row, err
	} else if !ok {
		return row, model.ErrNotFound
	}
	return row, model.ErrVersionConflict
}

func jsonMap(raw []byte) map[string]string {
	m := map[string]string{}
	_ = json.Unmarshal(raw, &m) // a hand-made row that is not a map reads as empty
	return m
}

// CreateAuthor adds an author; the audit row names the id only (a name is personal data).
func (r *Admin) CreateAuthor(ctx context.Context, actor uuid.UUID, a model.Author) (model.Author, error) {
	a.ID = newID()
	raw, err := json.Marshal(a.Role)
	if err != nil {
		return a, err
	}
	return a, r.tx(ctx, false, func(q *sqlcdb.Queries, tx pgx.Tx) error {
		if err := q.InsertAuthor(ctx, sqlcdb.InsertAuthorParams{ID: a.ID, Name: a.Name, Role: raw}); err != nil {
			return err
		}
		return record(ctx, tx, actor, "author.create", "author", a.ID, nil, nil)
	})
}

// ListAuthors returns the authors by name.
func (r *Admin) ListAuthors(ctx context.Context) ([]model.Author, error) {
	rows, err := r.q.ListAuthors(ctx)
	out := make([]model.Author, len(rows))
	for i, v := range rows {
		out[i] = model.Author{ID: v.ID, Name: v.Name, Role: jsonMap(v.Role)}
	}
	return out, err
}

// CreateTag adds a tag.
func (r *Admin) CreateTag(ctx context.Context, actor uuid.UUID, t model.Tag) (model.Tag, error) {
	t.ID = newID()
	raw, err := json.Marshal(t.Names)
	if err != nil {
		return t, err
	}
	return t, r.tx(ctx, false, func(q *sqlcdb.Queries, tx pgx.Tx) error {
		if err := q.InsertTag(ctx, sqlcdb.InsertTagParams{ID: t.ID, Slug: t.Slug, Names: raw}); err != nil {
			return err
		}
		return record(ctx, tx, actor, "tag.create", "tag", t.ID, nil, map[string]any{"slug": t.Slug})
	})
}

// ListTags returns the tags by slug.
func (r *Admin) ListTags(ctx context.Context) ([]model.Tag, error) {
	rows, err := r.q.ListTags(ctx)
	out := make([]model.Tag, len(rows))
	for i, v := range rows {
		out[i] = model.Tag{ID: v.ID, Slug: v.Slug, Names: jsonMap(v.Names)}
	}
	return out, err
}

// putTranslations writes each translation (in locale order, so two writers lock alike). A slug another article holds, in any
// locale or in its history, is SLUG_TAKEN; the slug a translation leaves goes to the history, so its old link still finds the
// article; a slug that comes back leaves it. before and after (before may be nil) note the slugs.
func putTranslations(ctx context.Context, q *sqlcdb.Queries, id string, trs map[string]model.Translation, before, after map[string]any) error {
	for _, l := range slices.Sorted(maps.Keys(trs)) {
		t := trs[l]
		old, err := q.TranslationSlug(ctx, sqlcdb.TranslationSlugParams{ArticleID: id, Locale: l})
		hasOld := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if taken, err := q.SlugTakenByOther(ctx, sqlcdb.SlugTakenByOtherParams{Slug: t.Slug, ArticleID: id}); err != nil {
			return err
		} else if taken {
			return model.ErrSlugTaken
		}
		if hasOld && old != t.Slug {
			if err := q.InsertSlugHistory(ctx, sqlcdb.InsertSlugHistoryParams{Locale: l, OldSlug: old, ArticleID: id}); err != nil {
				return err
			}
			if before != nil {
				before["slug."+l] = old
			}
		}
		body, err := json.Marshal(t.Blocks)
		if err != nil {
			return err
		}
		if err := q.DeleteSlugHistory(ctx, sqlcdb.DeleteSlugHistoryParams{Locale: l, OldSlug: t.Slug, ArticleID: id}); err != nil {
			return err
		}
		if err := q.UpsertTranslation(ctx, sqlcdb.UpsertTranslationParams{ArticleID: id, Locale: l, Title: t.Title, Slug: t.Slug, Excerpt: t.Excerpt, Body: body}); err != nil {
			return err
		}
		after["slug."+l] = t.Slug
	}
	return nil
}

func putTags(ctx context.Context, q *sqlcdb.Queries, id string, tagIDs []string) error {
	if err := q.DeleteArticleTags(ctx, id); err != nil || len(tagIDs) == 0 {
		return err
	}
	return q.InsertArticleTags(ctx, sqlcdb.InsertArticleTagsParams{ArticleID: id, TagIds: tagIDs})
}

// CreateArticle creates a DRAFT with its translations and tags.
func (r *Admin) CreateArticle(ctx context.Context, actor uuid.UUID, authorID string, readMinutes int32, tagIDs []string, trs map[string]model.Translation) (model.AdminArticle, error) {
	id := newID()
	err := r.tx(ctx, true, func(q *sqlcdb.Queries, tx pgx.Tx) error {
		if err := q.InsertArticle(ctx, sqlcdb.InsertArticleParams{ID: id, AuthorID: authorID, ReadMinutes: readMinutes}); err != nil {
			return err
		}
		after := map[string]any{"author_id": authorID, "read_minutes": readMinutes, "tag_ids": tagIDs}
		if err := putTranslations(ctx, q, id, trs, nil, after); err != nil {
			return err
		}
		if err := putTags(ctx, q, id, tagIDs); err != nil {
			return err
		}
		return record(ctx, tx, actor, "article.create", "article", id, nil, after)
	})
	if err != nil {
		return model.AdminArticle{}, err
	}
	return r.GetArticle(ctx, id)
}

// UpdateArticle changes what e holds, if the article is still at version.
func (r *Admin) UpdateArticle(ctx context.Context, actor uuid.UUID, id string, version int32, e model.ArticleEdit) (model.AdminArticle, error) {
	err := r.tx(ctx, len(e.Translations) > 0, func(q *sqlcdb.Queries, tx pgx.Tx) error {
		old, err := bump(ctx, q, id, version)
		if err != nil {
			return err
		}
		before, after := map[string]any{}, map[string]any{}
		if e.AuthorID != nil || e.ReadMinutes != nil {
			p := sqlcdb.UpdateArticleFieldsParams{ID: id, AuthorID: e.AuthorID}
			if e.AuthorID != nil {
				before["author_id"], after["author_id"] = old.AuthorID, *e.AuthorID
			}
			if e.ReadMinutes != nil {
				p.ReadMinutes = e.ReadMinutes
				before["read_minutes"], after["read_minutes"] = old.ReadMinutes, *e.ReadMinutes
			}
			if err := q.UpdateArticleFields(ctx, p); err != nil {
				return err
			}
		}
		if err := putTranslations(ctx, q, id, e.Translations, before, after); err != nil {
			return err
		}
		if e.TagIDs != nil {
			if err := putTags(ctx, q, id, *e.TagIDs); err != nil {
				return err
			}
			after["tag_ids"] = *e.TagIDs
		}
		return record(ctx, tx, actor, "article.update", "article", id, before, after)
	})
	if err != nil {
		return model.AdminArticle{}, err
	}
	return r.GetArticle(ctx, id)
}

// SetArticleStatus moves the article to status to, if the article is still at version and the move is allowed.
func (r *Admin) SetArticleStatus(ctx context.Context, actor uuid.UUID, id string, version int32, to string) (model.AdminArticle, error) {
	err := r.tx(ctx, false, func(q *sqlcdb.Queries, tx pgx.Tx) error {
		old, err := bump(ctx, q, id, version)
		if err != nil {
			return err
		}
		if !model.CanMove(old.Status, to) {
			return model.ErrInvalidTransition // rolls back the bump too
		}
		if err := q.SetArticleStatus(ctx, sqlcdb.SetArticleStatusParams{ID: id, Status: to}); err != nil {
			return err
		}
		return record(ctx, tx, actor, "article.status", "article", id, map[string]any{"status": old.Status}, map[string]any{"status": to})
	})
	if err != nil {
		return model.AdminArticle{}, err
	}
	return r.GetArticle(ctx, id)
}

// GetArticle returns an article in any status with every translation, its tags and old slugs.
func (r *Admin) GetArticle(ctx context.Context, id string) (model.AdminArticle, error) {
	row, err := r.q.AdminArticle(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.AdminArticle{}, model.ErrNotFound
	} else if err != nil {
		return model.AdminArticle{}, err
	}
	a := model.AdminArticle{ID: row.ID, Status: row.Status, Version: row.Version, AuthorID: row.AuthorID, ReadMinutes: int32(row.ReadMinutes),
		PublishedAt: row.PublishedAt, UpdatedAt: row.UpdatedAt, Translations: map[string]model.Translation{}}
	trs, err := r.q.AdminArticleTranslations(ctx, id)
	if err != nil {
		return a, err
	}
	for _, t := range trs {
		blocks, err := model.ParseBlocks(t.Body)
		if err != nil {
			return a, fmt.Errorf("article %s body: %w", id, err)
		}
		a.Translations[t.Locale] = model.Translation{Title: t.Title, Slug: t.Slug, Excerpt: t.Excerpt, Blocks: blocks}
	}
	if a.TagIDs, err = r.q.AdminArticleTagIDs(ctx, id); err != nil {
		return a, err
	}
	olds, err := r.q.AdminArticleOldSlugs(ctx, id)
	for _, o := range olds {
		a.OldSlugs = append(a.OldSlugs, model.LocalizedSlug{Locale: o.Locale, Slug: o.OldSlug})
	}
	return a, err
}

// ListArticles returns a page of the most recently changed articles, with only the vi title and slug; next is the token of the page after it.
func (r *Admin) ListArticles(ctx context.Context, status, token string) (out []model.AdminArticle, next string, err error) {
	p := sqlcdb.ListAdminArticlesParams{MaxRows: adminPage + 1}
	if status != "" {
		p.Status = &status
	}
	if p.AfterAt, p.AfterID, err = cursorOf(token); err != nil {
		return nil, "", err
	}
	rows, err := r.q.ListAdminArticles(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("list articles: %w", err)
	}
	if len(rows) > adminPage {
		next, rows = tokenOf(rows[adminPage-1].UpdatedAt, rows[adminPage-1].ID), rows[:adminPage]
	}
	for _, v := range rows {
		out = append(out, model.AdminArticle{ID: v.ID, Status: v.Status, Version: v.Version, UpdatedAt: v.UpdatedAt,
			Translations: map[string]model.Translation{"vi": {Title: v.Title, Slug: v.Slug}}})
	}
	return out, next, nil
}
