package staffapi

import (
	"context"
	"net/http"

	contentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1"
)

// Content routes (B8.1 PR2), on the staff-api listener: authors, tags and articles for the CONTENT_EDITOR. Like the catalog
// routes the bodies are the proto messages of content.v1.ContentAdminService in JSON form, and a request passes
// RequireStaff, user's AuthorizeStaff, and then content checks the token's CONTENT_EDITOR role again.
const (
	contentRoute   = "/admin/api/v1/content/"
	maxArticleBody = 256 << 10 // a translation's body may be 64 KiB, in two languages, plus JSON's escapes
)

// StaffContent is the content admin service as these routes need it (content.Client made for staff calls).
type StaffContent interface {
	CreateAuthor(ctx context.Context, r *contentv1.CreateAuthorRequest) (*contentv1.CreateAuthorResponse, error)
	ListAuthors(ctx context.Context, r *contentv1.ListAuthorsRequest) (*contentv1.ListAuthorsResponse, error)
	CreateTag(ctx context.Context, r *contentv1.CreateTagRequest) (*contentv1.CreateTagResponse, error)
	ListTags(ctx context.Context, r *contentv1.ListTagsRequest) (*contentv1.ListTagsResponse, error)
	CreateArticle(ctx context.Context, r *contentv1.CreateArticleRequest) (*contentv1.CreateArticleResponse, error)
	UpdateArticle(ctx context.Context, r *contentv1.UpdateArticleRequest) (*contentv1.UpdateArticleResponse, error)
	SetArticleStatus(ctx context.Context, r *contentv1.SetArticleStatusRequest) (*contentv1.SetArticleStatusResponse, error)
	GetAdminArticle(ctx context.Context, r *contentv1.GetAdminArticleRequest) (*contentv1.GetAdminArticleResponse, error)
	ListAdminArticles(ctx context.Context, r *contentv1.ListAdminArticlesRequest) (*contentv1.ListAdminArticlesResponse, error)
}

// WithContent adds the content routes to the handler.
func (h *StaffAdminHandler) WithContent(c StaffContent) *StaffAdminHandler {
	h.content = c
	return h
}

func (h *StaffAdminHandler) registerContent(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	read, write := h.routes(require)
	mux.Handle("GET "+contentRoute+"authors", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*contentv1.ListAuthorsResponse](h, w, r)(h.content.ListAuthors(r.Context(), &contentv1.ListAuthorsRequest{}))
	}))
	mux.Handle("POST "+contentRoute+"authors", write(change(h, maxAdminBody, func() *contentv1.CreateAuthorRequest { return &contentv1.CreateAuthorRequest{} }, nil, h.content.CreateAuthor)))
	mux.Handle("GET "+contentRoute+"tags", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*contentv1.ListTagsResponse](h, w, r)(h.content.ListTags(r.Context(), &contentv1.ListTagsRequest{}))
	}))
	mux.Handle("POST "+contentRoute+"tags", write(change(h, maxAdminBody, func() *contentv1.CreateTagRequest { return &contentv1.CreateTagRequest{} }, nil, h.content.CreateTag)))
	mux.Handle("GET "+contentRoute+"articles", read(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		answer[*contentv1.ListAdminArticlesResponse](h, w, r)(h.content.ListAdminArticles(r.Context(), &contentv1.ListAdminArticlesRequest{Status: q.Get("status"), PageToken: q.Get("pageToken")}))
	}))
	mux.Handle("POST "+contentRoute+"articles", write(change(h, maxArticleBody, func() *contentv1.CreateArticleRequest { return &contentv1.CreateArticleRequest{} }, nil, h.content.CreateArticle)))
	mux.Handle("GET "+contentRoute+"articles/{id}", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*contentv1.GetAdminArticleResponse](h, w, r)(h.content.GetAdminArticle(r.Context(), &contentv1.GetAdminArticleRequest{Id: r.PathValue("id")}))
	}))
	mux.Handle("PATCH "+contentRoute+"articles/{id}", write(change(h, maxArticleBody, func() *contentv1.UpdateArticleRequest { return &contentv1.UpdateArticleRequest{} },
		func(m *contentv1.UpdateArticleRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.content.UpdateArticle)))
	mux.Handle("POST "+contentRoute+"articles/{id}/status", write(change(h, maxAdminBody, func() *contentv1.SetArticleStatusRequest { return &contentv1.SetArticleStatusRequest{} },
		func(m *contentv1.SetArticleStatusRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.content.SetArticleStatus)))
}
