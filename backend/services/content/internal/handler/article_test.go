package handler_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	contentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/model"
)

type fakeUseCases struct {
	article model.Article
	err     error
	locale  string
}

func (f *fakeUseCases) BySlug(_ context.Context, _, locale string) (model.Article, error) {
	f.locale = locale
	return f.article, f.err
}
func (f *fakeUseCases) List(context.Context, string, int32, string) ([]model.Article, string, error) {
	return []model.Article{f.article}, "next", f.err
}

func TestOnlyTheGatewayMayCallContent(t *testing.T) {
	procs := append(authn.Procedures(contentv1.File_content_v1_content_proto.Services().ByName("ContentService")),
		authn.Procedures(contentv1.File_content_v1_admin_proto.Services().ByName("ContentAdminService"))...)
	if len(procs) != 11 || len(handler.Allow) != 11 {
		t.Fatalf("%d procedures, %d entries: an RPC was added without an entry", len(procs), len(handler.Allow))
	}
	for _, p := range procs {
		if got := handler.Allow[p]; len(got) != 1 || got[0] != "gateway" {
			t.Errorf("%s: %v, want gateway only", p, got)
		}
	}
}

func TestAnArticleIsMappedAndErrorsGetTheirCodes(t *testing.T) {
	uc := &fakeUseCases{article: model.Article{ID: "a", Slug: "s", Locale: "en", TagSlug: "t",
		Slugs:  []model.LocalizedSlug{{Locale: "vi", Slug: "v"}},
		Blocks: []model.Block{{Type: "list", Items: []model.ListItem{{Title: "x", Text: "y"}}}}}}
	s := handler.NewServer(uc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	res, err := s.GetArticleBySlug(context.Background(), connect.NewRequest(&contentv1.GetArticleBySlugRequest{Slug: "s", Locale: contentv1.Locale_LOCALE_EN}))
	if err != nil {
		t.Fatal(err)
	}
	a := res.Msg.GetArticle()
	if uc.locale != "en" || a.GetLocale() != contentv1.Locale_LOCALE_EN || a.GetTag().GetSlug() != "t" || a.GetSlugs()[0].GetLocale() != contentv1.Locale_LOCALE_VI ||
		a.GetBlocks()[0].GetType() != contentv1.BlockType_BLOCK_TYPE_LIST || a.GetBlocks()[0].GetItems()[0].GetTitle() != "x" {
		t.Errorf("mapped wrong: %v", a)
	}
	if _, err := s.GetArticleBySlug(context.Background(), connect.NewRequest(&contentv1.GetArticleBySlugRequest{})); err != nil || uc.locale != "" {
		t.Errorf("an unspecified locale is for the service to refuse: %v, locale %q", err, uc.locale)
	}
	for in, want := range map[error]connect.Code{model.ErrInvalidArgument: connect.CodeInvalidArgument, model.ErrNotFound: connect.CodeNotFound, io.ErrUnexpectedEOF: connect.CodeInternal} {
		uc.err = in
		_, err := s.ListArticles(context.Background(), connect.NewRequest(&contentv1.ListArticlesRequest{}))
		if connect.CodeOf(err) != want {
			t.Errorf("%v: %v, want %v", in, connect.CodeOf(err), want)
		}
	}
}
