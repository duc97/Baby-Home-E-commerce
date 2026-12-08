// Package handler serves content.v1.ContentService over connect-go: parse, call the service, map the result or the error. No business logic.
package handler

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	contentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1/contentv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/model"
)

// Allow says which callers may call what (go-common/authn): only the gateway calls content. Default deny.
var Allow = authn.Allow{
	contentv1connect.ContentServiceGetArticleBySlugProcedure: {"gateway"},
	contentv1connect.ContentServiceListArticlesProcedure:     {"gateway"},

	// The editors' side (admin.go): the service token here, the editor's own token checked by RequireRole.
	contentv1connect.ContentAdminServiceCreateAuthorProcedure:      {"gateway"},
	contentv1connect.ContentAdminServiceListAuthorsProcedure:       {"gateway"},
	contentv1connect.ContentAdminServiceCreateTagProcedure:         {"gateway"},
	contentv1connect.ContentAdminServiceListTagsProcedure:          {"gateway"},
	contentv1connect.ContentAdminServiceCreateArticleProcedure:     {"gateway"},
	contentv1connect.ContentAdminServiceUpdateArticleProcedure:     {"gateway"},
	contentv1connect.ContentAdminServiceSetArticleStatusProcedure:  {"gateway"},
	contentv1connect.ContentAdminServiceGetAdminArticleProcedure:   {"gateway"},
	contentv1connect.ContentAdminServiceListAdminArticlesProcedure: {"gateway"},
}

// UseCases is what the handler needs from the service layer — declared here, by its consumer.
type UseCases interface {
	BySlug(ctx context.Context, slug, locale string) (model.Article, error)
	List(ctx context.Context, locale string, size int32, token string) ([]model.Article, string, error)
}

// Server implements content.v1.ContentService.
type Server struct {
	uc  UseCases
	log *slog.Logger
}

var _ contentv1connect.ContentServiceHandler = (*Server)(nil)

// NewServer returns the handler.
func NewServer(uc UseCases, logger *slog.Logger) *Server { return &Server{uc: uc, log: logger} }

// GetArticleBySlug implements ContentService.GetArticleBySlug.
func (s *Server) GetArticleBySlug(ctx context.Context, req *connect.Request[contentv1.GetArticleBySlugRequest]) (*connect.Response[contentv1.GetArticleBySlugResponse], error) {
	a, err := s.uc.BySlug(ctx, req.Msg.GetSlug(), localeName(req.Msg.GetLocale()))
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&contentv1.GetArticleBySlugResponse{Article: msg(a)}), nil
}

// ListArticles implements ContentService.ListArticles.
func (s *Server) ListArticles(ctx context.Context, req *connect.Request[contentv1.ListArticlesRequest]) (*connect.Response[contentv1.ListArticlesResponse], error) {
	as, next, err := s.uc.List(ctx, localeName(req.Msg.GetLocale()), req.Msg.GetPageSize(), req.Msg.GetPageToken())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	res := &contentv1.ListArticlesResponse{NextPageToken: next}
	for _, a := range as {
		res.Articles = append(res.Articles, msg(a))
	}
	return connect.NewResponse(res), nil
}

// localeName is the locale in the form the database uses; "" for an unspecified one, which the service refuses.
func localeName(l contentv1.Locale) string {
	switch l {
	case contentv1.Locale_LOCALE_VI:
		return "vi"
	case contentv1.Locale_LOCALE_EN:
		return "en"
	default:
		return ""
	}
}

func localeOf(name string) contentv1.Locale {
	if name == "en" {
		return contentv1.Locale_LOCALE_EN
	}
	return contentv1.Locale_LOCALE_VI
}

var blockTypes = map[string]contentv1.BlockType{
	"heading": contentv1.BlockType_BLOCK_TYPE_HEADING, "text": contentv1.BlockType_BLOCK_TYPE_TEXT,
	"quote": contentv1.BlockType_BLOCK_TYPE_QUOTE, "list": contentv1.BlockType_BLOCK_TYPE_LIST,
}

var blockNames = func() map[contentv1.BlockType]string {
	out := map[contentv1.BlockType]string{}
	for name, t := range blockTypes {
		out[t] = name
	}
	return out
}()

func msg(a model.Article) *contentv1.Article {
	m := &contentv1.Article{Id: a.ID, Slug: a.Slug, Locale: localeOf(a.Locale), Title: a.Title, Excerpt: a.Excerpt,
		Author: &contentv1.Author{Name: a.AuthorName, Role: a.AuthorRole}, PublishedAt: timestamppb.New(a.PublishedAt), ReadMinutes: a.ReadMinutes}
	if a.TagSlug != "" {
		m.Tag = &contentv1.Tag{Slug: a.TagSlug, Name: a.TagName}
	}
	for _, s := range a.Slugs {
		m.Slugs = append(m.Slugs, &contentv1.LocalizedSlug{Locale: localeOf(s.Locale), Slug: s.Slug})
	}
	for _, b := range a.Blocks {
		m.Blocks = append(m.Blocks, blockMsg(b))
	}
	return m
}

func blockMsg(b model.Block) *contentv1.Block {
	pb := &contentv1.Block{Type: blockTypes[b.Type], Text: b.Text}
	for _, it := range b.Items {
		pb.Items = append(pb.Items, &contentv1.ListItem{Title: it.Title, Text: it.Text})
	}
	return pb
}

func (s *Server) toConnect(ctx context.Context, err error) error { return toConnect(ctx, s.log, err) }

// reasonHeader carries the machine-readable reason of an admin refusal (the gateway reads it).
const reasonHeader = "Error-Reason"

func toConnect(ctx context.Context, log *slog.Logger, err error) error {
	var reason *model.Reason
	switch {
	case errors.As(err, &reason): // the editor's refusals: a code per kind, the reason in a header
		code := connect.CodeInvalidArgument
		if errors.Is(err, model.ErrAlreadyExists) {
			code = connect.CodeAlreadyExists
		} else if errors.Is(err, model.ErrFailedPrecondition) {
			code = connect.CodeFailedPrecondition
		}
		e := connect.NewError(code, errors.New(reason.Code))
		e.Meta().Set(reasonHeader, reason.Code)
		return e
	case errors.Is(err, model.ErrUnauthenticated):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("unauthenticated"))
	case errors.Is(err, model.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, model.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, errors.New("not found"))
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, errors.New("request canceled"))
	case errors.Is(err, context.DeadlineExceeded), postgres.Unreachable(err):
		log.WarnContext(ctx, "content rpc: unavailable", "error", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("unavailable"))
	default:
		log.ErrorContext(ctx, "content rpc failed", "error", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}
