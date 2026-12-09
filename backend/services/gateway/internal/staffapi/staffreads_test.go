package staffapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type bucket struct{ read, reveal, write, stepUp time.Duration }

func (b bucket) AllowStaffRead(string) time.Duration   { return b.read }
func (b bucket) AllowStaffReveal(string) time.Duration { return b.reveal }
func (b bucket) AllowStaffWrite(string) time.Duration  { return b.write }
func (b bucket) AllowStaffStepUp(string) time.Duration { return b.stepUp }

func TestSpentAnswers429WithRetryAfterWhenTheSessionBucketIsEmpty(t *testing.T) {
	for name, tc := range map[string]struct {
		h      *StaffAdminHandler
		reveal bool
		want   int
	}{
		"no limiter set":  {&StaffAdminHandler{}, false, 200},
		"read allowed":    {(&StaffAdminHandler{}).WithReadLimits(bucket{}), false, 200},
		"read empty":      {(&StaffAdminHandler{}).WithReadLimits(bucket{read: 3 * time.Second}), false, 429},
		"reveal empty":    {(&StaffAdminHandler{}).WithReadLimits(bucket{reveal: time.Minute}), true, 429},
		"reveal not read": {(&StaffAdminHandler{}).WithReadLimits(bucket{read: time.Minute}), true, 200},
	} {
		w := httptest.NewRecorder()
		tc.h.spent(w, httptest.NewRequest(http.MethodGet, "/", nil), tc.reveal) // answers 429 itself, else leaves the 200 default
		if w.Code != tc.want || (tc.want == 429 && w.Header().Get("Retry-After") == "") {
			t.Errorf("%s: %d retry-after %q, want %d", name, w.Code, w.Header().Get("Retry-After"), tc.want)
		}
	}
}

func TestWriteBucketEmptyIs429AndLeavesReadsAlone(t *testing.T) {
	h := (&StaffAdminHandler{}).WithReadLimits(bucket{write: time.Second})
	w := httptest.NewRecorder()
	if !h.limited(w, httptest.NewRequest(http.MethodPost, "/", nil), "write", StaffReadLimiter.AllowStaffWrite) || w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Errorf("write: %d retry-after %q, want 429", w.Code, w.Header().Get("Retry-After"))
	}
	if h.spent(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), false) {
		t.Error("an empty write bucket must not stop reads")
	}
}
