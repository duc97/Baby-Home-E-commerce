package graph_test

import (
	"strings"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
)

func TestAnArticleIsReadBySlugAndAnUnknownOneIsNullNotAnError(t *testing.T) {
	text := "Mẹ ơi"
	f := &fake{article: &model.Article{ID: "a1", Slug: "an-dam", Locale: model.LocaleVi, Title: "Ăn dặm", Slugs: []*model.LocalizedSlug{{Locale: model.LocaleEn, Slug: "weaning"}},
		Blocks: []*model.ArticleBlock{{Type: model.ArticleBlockTypeText, Text: &text}, {Type: model.ArticleBlockTypeList, Items: []*model.ArticleListItem{{Title: "a", Text: "b"}}}},
		Author: &model.ArticleAuthor{Name: "Hà"}, PublishedAt: "2026-08-28T03:00:00Z", ReadMinutes: 5}}

	resp, _ := run(t, f, `{ article(slug: "weaning", locale: EN) { slug locale slugs { locale slug } title blocks { type text items { title text } } author { name role } tag { slug } publishedAt readMinutes } }`)

	got := string(resp.Data["article"])
	if len(resp.Errors) != 0 || f.articleLocale != model.LocaleEn || !strings.Contains(got, `"slug":"an-dam"`) || !strings.Contains(got, `"type":"LIST"`) ||
		!strings.Contains(got, `"text":"Mẹ ơi","items":null`) || !strings.Contains(got, `"tag":null`) {
		t.Fatalf("response = %+v %s", resp.Errors, got)
	}
	f.article = nil
	if resp, _ := run(t, f, `{ article(slug: "x", locale: VI) { id } }`); len(resp.Errors) != 0 || string(resp.Data["article"]) != "null" {
		t.Errorf("not found: %+v %s", resp.Errors, resp.Data["article"])
	}
}

func TestAPageOfArticlesOutsideOneToFiftyIsRefusedBeforeContentIsAsked(t *testing.T) {
	f := &fake{article: &model.Article{ID: "a1"}}
	if resp, _ := run(t, f, `{ articles(locale: VI) { nodes { id } pageInfo { hasNextPage } } }`); len(resp.Errors) != 0 || f.articleFirst != 12 {
		t.Errorf("default page: %+v, asked for %d", resp.Errors, f.articleFirst)
	}
	for _, first := range []string{"0", "-1", "51"} {
		f.articleFirst = 0
		if resp, _ := run(t, f, `{ articles(locale: VI, first: `+first+`) { nodes { id } } }`); code(resp) != "BAD_USER_INPUT" || f.articleFirst != 0 {
			t.Errorf("first %s: %+v (asked %d)", first, resp.Errors, f.articleFirst)
		}
	}
}
