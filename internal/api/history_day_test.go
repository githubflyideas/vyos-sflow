package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// historyDay refuses a day that is not whole hours, is longer than a day
// and a bit, is in the future, or reaches back past the summaries, before
// it touches the store.
func TestHistoryDayRefusesBadDays(t *testing.T) {
	s := &Server{}
	now := time.Now().UTC().Truncate(time.Hour)
	ms := func(d time.Time) int64 { return d.UnixMilli() }
	for name, q := range map[string]string{
		"no from or to": "dim=host",
		"half hour":     fmt.Sprintf("dim=host&from=%d&to=%d", ms(now.Add(-72*time.Hour).Add(30*time.Minute)), ms(now.Add(-48*time.Hour))),
		"two days":      fmt.Sprintf("dim=host&from=%d&to=%d", ms(now.Add(-96*time.Hour)), ms(now.Add(-48*time.Hour))),
		"the future":    fmt.Sprintf("dim=host&from=%d&to=%d", ms(now), ms(now.Add(24*time.Hour))),
		"past 6 days":   fmt.Sprintf("dim=host&from=%d&to=%d", ms(now.Add(-7*24*time.Hour)), ms(now.Add(-6*24*time.Hour-time.Hour*0))),
		"backwards":     fmt.Sprintf("dim=host&from=%d&to=%d", ms(now.Add(-48*time.Hour)), ms(now.Add(-72*time.Hour))),
	} {
		w := httptest.NewRecorder()
		s.historyDay(w, httptest.NewRequest("GET", "/api/history/day?"+q, nil))
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, w.Code)
		}
	}
}
