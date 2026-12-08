package content

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	contentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1/contentv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

// The editors' writes (B8.1 PR2) go through a Client of their own, made for them: its bulkhead and breaker are not the
// shoppers'. Failures are content's raw connect errors, so the staff routes can read its codes and reasons; a call the
// bulkhead or the breaker refused is model.ErrShed.

// ForwardStaffToken is the client option that adds the editor's X-Staff-Token (user.WithStaffToken) to the editors'
// calls and to nothing else.
func ForwardStaffToken() connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if tok := user.StaffToken(ctx); tok != "" && strings.HasPrefix(req.Spec().Procedure, "/"+contentv1connect.ContentAdminServiceName+"/") {
				req.Header().Set(authn.StaffTokenHeader, tok)
			}
			return next(ctx, req)
		}
	})
}

// CreateAuthor adds an author.
func (c *Client) CreateAuthor(ctx context.Context, r *contentv1.CreateAuthorRequest) (*contentv1.CreateAuthorResponse, error) {
	return callAs(ctx, c, c.admin.CreateAuthor, r, nil)
}

// ListAuthors returns the authors.
func (c *Client) ListAuthors(ctx context.Context, r *contentv1.ListAuthorsRequest) (*contentv1.ListAuthorsResponse, error) {
	return callAs(ctx, c, c.admin.ListAuthors, r, nil)
}

// CreateTag adds a tag.
func (c *Client) CreateTag(ctx context.Context, r *contentv1.CreateTagRequest) (*contentv1.CreateTagResponse, error) {
	return callAs(ctx, c, c.admin.CreateTag, r, nil)
}

// ListTags returns the tags.
func (c *Client) ListTags(ctx context.Context, r *contentv1.ListTagsRequest) (*contentv1.ListTagsResponse, error) {
	return callAs(ctx, c, c.admin.ListTags, r, nil)
}

// CreateArticle creates a DRAFT article.
func (c *Client) CreateArticle(ctx context.Context, r *contentv1.CreateArticleRequest) (*contentv1.CreateArticleResponse, error) {
	return callAs(ctx, c, c.admin.CreateArticle, r, nil)
}

// UpdateArticle changes an article's fields, translations and tags.
func (c *Client) UpdateArticle(ctx context.Context, r *contentv1.UpdateArticleRequest) (*contentv1.UpdateArticleResponse, error) {
	return callAs(ctx, c, c.admin.UpdateArticle, r, nil)
}

// SetArticleStatus publishes, archives or reverts an article.
func (c *Client) SetArticleStatus(ctx context.Context, r *contentv1.SetArticleStatusRequest) (*contentv1.SetArticleStatusResponse, error) {
	return callAs(ctx, c, c.admin.SetArticleStatus, r, nil)
}

// GetAdminArticle returns an article in any status.
func (c *Client) GetAdminArticle(ctx context.Context, r *contentv1.GetAdminArticleRequest) (*contentv1.GetAdminArticleResponse, error) {
	return callAs(ctx, c, c.admin.GetAdminArticle, r, nil)
}

// ListAdminArticles returns a page of the articles in any status.
func (c *Client) ListAdminArticles(ctx context.Context, r *contentv1.ListAdminArticlesRequest) (*contentv1.ListAdminArticlesResponse, error) {
	return callAs(ctx, c, c.admin.ListAdminArticles, r, nil)
}
