package handler_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	contentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1/contentv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/model"
)

// spyAdmin records the account each write was made for; the use cases a test does not reach are the embedded nil interface's.
type spyAdmin struct {
	handler.AdminUseCases
	actors []uuid.UUID
	edit   model.ArticleEdit
	err    error
}

func (s *spyAdmin) GetArticle(context.Context, string) (model.AdminArticle, error) {
	return model.AdminArticle{ID: "a", Status: model.Draft, Translations: map[string]model.Translation{"vi": {Title: "t"}}}, s.err
}

func (s *spyAdmin) UpdateArticle(_ context.Context, actor uuid.UUID, _ string, _ int32, e model.ArticleEdit) (model.AdminArticle, error) {
	s.actors, s.edit = append(s.actors, actor), e
	return model.AdminArticle{ID: "a"}, s.err
}

func staffKeys(t *testing.T) (*authn.Issuer, *authn.Verifier) {
	t.Helper()
	iss, err := authn.NewAdminIssuer(strings.Repeat("7", 64))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(iss.JWKSHandler())
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	v := authn.NewVerifier(ctx, authn.VerifierConfig{URL: srv.URL, Audience: authn.AdminAudience})
	probe, _, _ := iss.IssueRoles("p", "s", nil)
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if _, r := v.VerifyStaff(ctx, probe); r == authn.Valid {
			return iss, v
		}
	}
	t.Fatal("the admin keys were never fetched")
	return nil, nil
}

func adminClient(t *testing.T, v authn.StaffVerifier, uc handler.AdminUseCases) contentv1connect.ContentAdminServiceClient {
	t.Helper()
	path, h := contentv1connect.NewContentAdminServiceHandler(handler.NewAdminServer(uc, slog.New(slog.NewTextHandler(io.Discard, nil))),
		connect.WithInterceptors(authn.RequireRole(v, "CONTENT_EDITOR")))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return contentv1connect.NewContentAdminServiceClient(http.DefaultClient, srv.URL)
}

func withToken[T any](m *T, tok string) *connect.Request[T] {
	r := connect.NewRequest(m)
	if tok != "" {
		r.Header().Set(authn.StaffTokenHeader, tok)
	}
	return r
}

// Only a CONTENT_EDITOR gets in: not an ADMIN, not a SUPPORT, not a missing or garbage token. A write acts as the token's
// account, and an update reaches the use case as the editor made it (a tag list that is set and empty stays set).
func TestOnlyAContentEditorMayWrite(t *testing.T) {
	iss, v := staffKeys(t)
	spy := &spyAdmin{}
	c := adminClient(t, v, spy)
	ctx, acct := context.Background(), uuid.New()
	editor, _, _ := iss.IssueRoles(acct.String(), "sid", []string{"SUPPORT", "CONTENT_EDITOR"})
	admin, _, _ := iss.IssueRoles(acct.String(), "sid", []string{"ADMIN"})
	for name, tc := range map[string]struct {
		tok  string
		want connect.Code
	}{"no token": {"", connect.CodeUnauthenticated}, "garbage": {"x.y.z", connect.CodeUnauthenticated}, "an ADMIN": {admin, connect.CodePermissionDenied}} {
		_, werr := c.UpdateArticle(ctx, withToken(&contentv1.UpdateArticleRequest{}, tc.tok))
		_, rerr := c.GetAdminArticle(ctx, withToken(&contentv1.GetAdminArticleRequest{}, tc.tok))
		if connect.CodeOf(werr) != tc.want || connect.CodeOf(rerr) != tc.want {
			t.Errorf("%s: write %v, read %v, want %v", name, werr, rerr, tc.want)
		}
	}
	if len(spy.actors) != 0 {
		t.Fatal("a refused call reached the use case")
	}
	if _, err := c.UpdateArticle(ctx, withToken(&contentv1.UpdateArticleRequest{Id: "a", TagIds: &contentv1.TagIds{}, Translations: map[string]*contentv1.Translation{
		"vi": {Title: "t", Blocks: []*contentv1.Block{{Type: contentv1.BlockType_BLOCK_TYPE_QUOTE, Text: "q"}}}}}, editor)); err != nil {
		t.Fatal(err)
	}
	if spy.actors[0] != acct || spy.edit.TagIDs == nil || len(*spy.edit.TagIDs) != 0 || spy.edit.AuthorID != nil || spy.edit.Translations["vi"].Blocks[0].Type != "quote" {
		t.Errorf("actor %v, edit %+v", spy.actors, spy.edit)
	}
	res, err := c.GetAdminArticle(ctx, withToken(&contentv1.GetAdminArticleRequest{Id: "a"}, editor))
	if err != nil || res.Msg.GetArticle().GetTranslations()["vi"].GetTitle() != "t" {
		t.Errorf("%v, %v", res, err)
	}
}

// An editor's refusal says which one in the Error-Reason header; the gateway switches on it.
func TestAnEditorsRefusalCarriesItsReason(t *testing.T) {
	iss, v := staffKeys(t)
	spy := &spyAdmin{}
	c := adminClient(t, v, spy)
	tok, _, _ := iss.IssueRoles(uuid.NewString(), "sid", []string{"CONTENT_EDITOR"})
	for err, want := range map[error]struct {
		code   connect.Code
		reason string
	}{
		model.ErrSlugTaken:         {connect.CodeAlreadyExists, "SLUG_TAKEN"},
		model.ErrVersionConflict:   {connect.CodeFailedPrecondition, "VERSION_CONFLICT"},
		model.ErrInvalidTransition: {connect.CodeInvalidArgument, "INVALID_TRANSITION"},
		model.ErrNotFound:          {connect.CodeNotFound, ""},
	} {
		spy.err = err
		_, got := c.UpdateArticle(context.Background(), withToken(&contentv1.UpdateArticleRequest{Id: "a"}, tok))
		var ce *connect.Error
		if connect.CodeOf(got) != want.code || !errors.As(got, &ce) || ce.Meta().Get("Error-Reason") != want.reason {
			t.Errorf("%v: %v, want %v with reason %q", err, got, want.code, want.reason)
		}
	}
}
