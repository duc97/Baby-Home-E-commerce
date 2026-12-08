package model_test

import (
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/content/internal/model"
)

func TestABlockThatCannotBeReadIsDroppedAndTheRestOfTheBodyStays(t *testing.T) {
	got, err := model.ParseBlocks([]byte(`[{"type":"heading","text":"h"},{"type":"text","text":5},{"type":"video"},{"type":"list","items":"x"},{"type":"list","items":[{"title":"a","text":"b"}]}]`))
	if err != nil || len(got) != 2 || got[0].Text != "h" || got[1].Items[0].Title != "a" {
		t.Errorf("%+v, %v: want the heading and the good list only", got, err)
	}
	if _, err := model.ParseBlocks([]byte(`{}`)); err == nil {
		t.Error("a body that is not an array is an error")
	}
}

func TestAnArticleMovesOnlyAlongTheAllowedStatuses(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		ok       bool
	}{
		{model.Draft, model.Published, true}, {model.Published, model.Draft, true}, {model.Published, model.Archived, true}, {model.Archived, model.Draft, true},
		{model.Draft, model.Archived, false}, {model.Archived, model.Published, false}, {model.Draft, model.Draft, false}, {"", model.Draft, false},
	} {
		if model.CanMove(tc.from, tc.to) != tc.ok {
			t.Errorf("%s to %s: want %v", tc.from, tc.to, tc.ok)
		}
	}
}

func TestOnlyLowercaseWordsJoinedByHyphensAreSlugs(t *testing.T) {
	for s, ok := range map[string]bool{"an-dam": true, "a1": true, "": false, "An-dam": false, "ăn-dặm": false, "a--b": false, "-a": false, "a b": false, string(make([]byte, 201)): false} {
		if model.ValidSlug(s) != ok {
			t.Errorf("%q: want %v", s, ok)
		}
	}
}
