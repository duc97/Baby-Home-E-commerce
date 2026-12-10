package consent

import (
	"testing"
	"time"
)

func TestTheLatestAnswerCountsAndAGrantCoversOnlyWhatCameAfterIt(t *testing.T) {
	tab, base := NewTable(), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	k := Key("u", "PERSONALIZATION")
	if tab.Known("u", "PERSONALIZATION") || tab.Allows("u", "PERSONALIZATION", base) {
		t.Fatal("an empty table knows or allows something")
	}
	tab.apply(k, true, base)
	if !tab.Known("u", "PERSONALIZATION") || !tab.Allows("u", "PERSONALIZATION", base.Add(time.Hour)) {
		t.Error("a grant does not cover a later event")
	}
	if tab.Allows("u", "PERSONALIZATION", base.Add(-time.Second)) {
		t.Error("a grant covers an event from before it")
	}
	tab.apply(k, false, base.Add(time.Hour))
	if tab.Allows("u", "PERSONALIZATION", base.Add(2*time.Hour)) || !tab.Known("u", "PERSONALIZATION") {
		t.Error("a withdrawal does not stop later events, or is forgotten")
	}
	tab.apply(k, true, base.Add(30*time.Minute)) // a late, older answer
	if tab.Allows("u", "PERSONALIZATION", base.Add(2*time.Hour)) {
		t.Error("an older answer replaced a newer one")
	}
	if !tab.Newer("u", "PERSONALIZATION", base) || tab.Newer("u", "PERSONALIZATION", base.Add(2*time.Hour)) {
		t.Error("Newer is wrong")
	}
	if tab.Allows("u", "MARKETING", base.Add(2*time.Hour)) {
		t.Error("an answer to one purpose counts for another")
	}
}
