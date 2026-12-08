package handler

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	contentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1/contentv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/model"
)

// AdminUseCases is what the admin handler needs from the service layer (service.Admin).
type AdminUseCases interface {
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

// AdminServer implements content.v1.ContentAdminService. It is mounted behind authn.RequireRole, which puts the editor's
// account in the context; the audit log names that account, never a field of a message.
type AdminServer struct {
	uc  AdminUseCases
	log *slog.Logger
}

var _ contentv1connect.ContentAdminServiceHandler = (*AdminServer)(nil)

// NewAdminServer returns the handler.
func NewAdminServer(uc AdminUseCases, logger *slog.Logger) *AdminServer {
	return &AdminServer{uc: uc, log: logger}
}

func actor(ctx context.Context) (uuid.UUID, error) {
	if a, ok := authn.StaffFrom(ctx); ok {
		return a, nil
	}
	return uuid.Nil, model.ErrUnauthenticated // not behind RequireRole: nothing to act as
}

// CreateAuthor implements ContentAdminService.CreateAuthor.
func (s *AdminServer) CreateAuthor(ctx context.Context, req *connect.Request[contentv1.CreateAuthorRequest]) (*connect.Response[contentv1.CreateAuthorResponse], error) {
	act, err := actor(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	a, err := s.uc.CreateAuthor(ctx, act, model.Author{Name: req.Msg.GetName(), Role: req.Msg.GetRole()})
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&contentv1.CreateAuthorResponse{Author: &contentv1.AdminAuthor{Id: a.ID, Name: a.Name, Role: a.Role}}), nil
}

// ListAuthors implements ContentAdminService.ListAuthors.
func (s *AdminServer) ListAuthors(ctx context.Context, _ *connect.Request[contentv1.ListAuthorsRequest]) (*connect.Response[contentv1.ListAuthorsResponse], error) {
	as, err := s.uc.ListAuthors(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	res := &contentv1.ListAuthorsResponse{}
	for _, a := range as {
		res.Authors = append(res.Authors, &contentv1.AdminAuthor{Id: a.ID, Name: a.Name, Role: a.Role})
	}
	return connect.NewResponse(res), nil
}

// CreateTag implements ContentAdminService.CreateTag.
func (s *AdminServer) CreateTag(ctx context.Context, req *connect.Request[contentv1.CreateTagRequest]) (*connect.Response[contentv1.CreateTagResponse], error) {
	act, err := actor(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	t, err := s.uc.CreateTag(ctx, act, model.Tag{Slug: req.Msg.GetSlug(), Names: req.Msg.GetNames()})
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&contentv1.CreateTagResponse{Tag: &contentv1.AdminTag{Id: t.ID, Slug: t.Slug, Names: t.Names}}), nil
}

// ListTags implements ContentAdminService.ListTags.
func (s *AdminServer) ListTags(ctx context.Context, _ *connect.Request[contentv1.ListTagsRequest]) (*connect.Response[contentv1.ListTagsResponse], error) {
	ts, err := s.uc.ListTags(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	res := &contentv1.ListTagsResponse{}
	for _, t := range ts {
		res.Tags = append(res.Tags, &contentv1.AdminTag{Id: t.ID, Slug: t.Slug, Names: t.Names})
	}
	return connect.NewResponse(res), nil
}

// CreateArticle implements ContentAdminService.CreateArticle.
func (s *AdminServer) CreateArticle(ctx context.Context, req *connect.Request[contentv1.CreateArticleRequest]) (*connect.Response[contentv1.CreateArticleResponse], error) {
	act, err := actor(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	m := req.Msg
	a, err := s.uc.CreateArticle(ctx, act, m.GetAuthorId(), m.GetReadMinutes(), m.GetTagIds(), translationsOf(m.GetTranslations()))
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&contentv1.CreateArticleResponse{Article: adminMsg(a)}), nil
}

// UpdateArticle implements ContentAdminService.UpdateArticle.
func (s *AdminServer) UpdateArticle(ctx context.Context, req *connect.Request[contentv1.UpdateArticleRequest]) (*connect.Response[contentv1.UpdateArticleResponse], error) {
	act, err := actor(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	m := req.Msg
	e := model.ArticleEdit{AuthorID: m.AuthorId, ReadMinutes: m.ReadMinutes, Translations: translationsOf(m.GetTranslations())}
	if m.TagIds != nil {
		ids := m.TagIds.GetIds()
		e.TagIDs = &ids
	}
	a, err := s.uc.UpdateArticle(ctx, act, m.GetId(), m.GetVersion(), e)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&contentv1.UpdateArticleResponse{Article: adminMsg(a)}), nil
}

// SetArticleStatus implements ContentAdminService.SetArticleStatus.
func (s *AdminServer) SetArticleStatus(ctx context.Context, req *connect.Request[contentv1.SetArticleStatusRequest]) (*connect.Response[contentv1.SetArticleStatusResponse], error) {
	act, err := actor(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	a, err := s.uc.SetArticleStatus(ctx, act, req.Msg.GetId(), req.Msg.GetVersion(), req.Msg.GetStatus())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&contentv1.SetArticleStatusResponse{Article: adminMsg(a)}), nil
}

// GetAdminArticle implements ContentAdminService.GetAdminArticle.
func (s *AdminServer) GetAdminArticle(ctx context.Context, req *connect.Request[contentv1.GetAdminArticleRequest]) (*connect.Response[contentv1.GetAdminArticleResponse], error) {
	a, err := s.uc.GetArticle(ctx, req.Msg.GetId())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&contentv1.GetAdminArticleResponse{Article: adminMsg(a)}), nil
}

// ListAdminArticles implements ContentAdminService.ListAdminArticles.
func (s *AdminServer) ListAdminArticles(ctx context.Context, req *connect.Request[contentv1.ListAdminArticlesRequest]) (*connect.Response[contentv1.ListAdminArticlesResponse], error) {
	as, next, err := s.uc.ListArticles(ctx, req.Msg.GetStatus(), req.Msg.GetPageToken())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	res := &contentv1.ListAdminArticlesResponse{NextPageToken: next}
	for _, a := range as {
		res.Articles = append(res.Articles, adminMsg(a))
	}
	return connect.NewResponse(res), nil
}

func translationsOf(in map[string]*contentv1.Translation) map[string]model.Translation {
	out := make(map[string]model.Translation, len(in))
	for l, t := range in {
		mt := model.Translation{Title: t.GetTitle(), Slug: t.GetSlug(), Excerpt: t.GetExcerpt()}
		for _, b := range t.GetBlocks() {
			mb := model.Block{Type: blockNames[b.GetType()], Text: b.GetText()}
			for _, it := range b.GetItems() {
				mb.Items = append(mb.Items, model.ListItem{Title: it.GetTitle(), Text: it.GetText()})
			}
			mt.Blocks = append(mt.Blocks, mb)
		}
		out[l] = mt
	}
	return out
}

func adminMsg(a model.AdminArticle) *contentv1.AdminArticle {
	m := &contentv1.AdminArticle{Id: a.ID, Status: a.Status, Version: a.Version, AuthorId: a.AuthorID, ReadMinutes: a.ReadMinutes,
		TagIds: a.TagIDs, UpdatedAt: timestamppb.New(a.UpdatedAt), Translations: map[string]*contentv1.Translation{}}
	if a.PublishedAt != nil {
		m.PublishedAt = timestamppb.New(*a.PublishedAt)
	}
	for l, t := range a.Translations {
		mt := &contentv1.Translation{Title: t.Title, Slug: t.Slug, Excerpt: t.Excerpt}
		for _, b := range t.Blocks {
			mt.Blocks = append(mt.Blocks, blockMsg(b))
		}
		m.Translations[l] = mt
	}
	for _, s := range a.OldSlugs {
		m.OldSlugs = append(m.OldSlugs, &contentv1.LocalizedSlug{Locale: localeOf(s.Locale), Slug: s.Slug})
	}
	return m
}
