package content_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	contentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1/contentv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/catalog"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/content"
)

type stub struct {
	contentv1connect.UnimplementedContentServiceHandler
	err   error
	calls int
	next  string
}

func (s *stub) GetArticleBySlug(context.Context, *connect.Request[contentv1.GetArticleBySlugRequest]) (*connect.Response[contentv1.GetArticleBySlugResponse], error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(&contentv1.GetArticleBySlugResponse{Article: &contentv1.Article{
		Id: "a1", Slug: "weaning", Locale: contentv1.Locale_LOCALE_EN, Title: "Weaning", Author: &contentv1.Author{Name: "Hà"},
		Slugs:       []*contentv1.LocalizedSlug{{Locale: contentv1.Locale_LOCALE_VI, Slug: "an-dam"}},
		Tag:         &contentv1.Tag{Slug: "t", Name: "T"},
		PublishedAt: timestamppb.New(time.Date(2026, 8, 28, 10, 0, 0, 0, time.FixedZone("ICT", 7*3600))), ReadMinutes: 5,
		Blocks: []*contentv1.Block{{Type: contentv1.BlockType_BLOCK_TYPE_QUOTE, Text: "q"}, {Type: contentv1.BlockType_BLOCK_TYPE_LIST, Items: []*contentv1.ListItem{{Title: "a", Text: "b"}}}}}}), nil
}

func (s *stub) ListArticles(context.Context, *connect.Request[contentv1.ListArticlesRequest]) (*connect.Response[contentv1.ListArticlesResponse], error) {
	return connect.NewResponse(&contentv1.ListArticlesResponse{NextPageToken: s.next, Articles: []*contentv1.Article{{Id: "a1"}}}), nil
}

func newClient(t *testing.T, s *stub) *content.Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(contentv1connect.NewContentServiceHandler(s))
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return content.New(catalog.HTTPClient(), srv.URL, time.Second, content.Resilience{MaxInFlight: 4, Logger: slog.New(slog.DiscardHandler)})
}

func TestAnArticleIsMappedWithItsSlugsBlocksAndAnRFC3339Time(t *testing.T) {
	a, err := newClient(t, &stub{}).ArticleBySlug(context.Background(), "an-dam", model.LocaleEn)
	if err != nil || a.Slug != "weaning" || a.Locale != model.LocaleEn || a.Slugs[0].Locale != model.LocaleVi || a.Tag.Slug != "t" || a.PublishedAt != "2026-08-28T03:00:00Z" || a.ReadMinutes != 5 {
		t.Fatalf("%+v, %v", a, err)
	}
	if len(a.Blocks) != 2 || a.Blocks[0].Type != model.ArticleBlockTypeQuote || *a.Blocks[0].Text != "q" || a.Blocks[0].Items != nil || a.Blocks[1].Text != nil || a.Blocks[1].Items[0].Title != "a" {
		t.Errorf("blocks: a LIST has items and no text, any other type has text and no items: %+v", a.Blocks)
	}
}

func TestAPageHasACursorOnlyWhileThereIsMore(t *testing.T) {
	s := &stub{next: "n"}
	page, err := newClient(t, s).Articles(context.Background(), model.LocaleVi, 12, "")
	if err != nil || len(page.Nodes) != 1 || !page.PageInfo.HasNextPage || *page.PageInfo.EndCursor != "n" {
		t.Errorf("%+v, %v", page, err)
	}
	s.next = ""
	if page, err = newClient(t, s).Articles(context.Background(), model.LocaleVi, 12, ""); err != nil || page.PageInfo.HasNextPage || page.PageInfo.EndCursor != nil {
		t.Errorf("last page %+v, %v", page, err)
	}
}

func TestErrorsAreMappedAndOnlyContentBeingDownTripsTheBreaker(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want error
	}{
		"not found":   {connect.NewError(connect.CodeNotFound, errors.New("x")), model.ErrNotFound},
		"bad request": {connect.NewError(connect.CodeInvalidArgument, errors.New("x")), model.ErrInvalidArgument},
		"down":        {connect.NewError(connect.CodeUnavailable, errors.New("x")), model.ErrUnavailable},
		"a bug":       {connect.NewError(connect.CodeInternal, errors.New("x")), model.ErrUnavailable},
	} {
		if _, err := newClient(t, &stub{err: tc.err}).ArticleBySlug(context.Background(), "s", model.LocaleVi); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	for name, code := range map[string]connect.Code{"wrong slugs": connect.CodeNotFound, "content down": connect.CodeUnavailable} {
		s := &stub{err: connect.NewError(code, errors.New("x"))}
		c := newClient(t, s)
		for range 30 {
			_, _ = c.ArticleBySlug(context.Background(), "s", model.LocaleVi)
		}
		if shed := s.calls < 30; shed != (code == connect.CodeUnavailable) {
			t.Errorf("%s: %d of 30 calls reached content; the breaker must open for an outage and never for a wrong slug", name, s.calls)
		}
	}
}
