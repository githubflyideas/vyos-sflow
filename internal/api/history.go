package api

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/store"
)

const maxHistory = store.DetailDays * 24 * time.Hour

var ranges = map[string]time.Duration{"5m": 5 * time.Minute, "15m": 15 * time.Minute, "30m": 30 * time.Minute, "1h": time.Hour, "2h": 2 * time.Hour, "4h": 4 * time.Hour, "6h": 6 * time.Hour, "8h": 8 * time.Hour, "12h": 12 * time.Hour, "18h": 18 * time.Hour, "1d": 24 * time.Hour, "24h": 24 * time.Hour, "2d": 48 * time.Hour, "48h": 48 * time.Hour, "3d": 72 * time.Hour, "4d": 96 * time.Hour, "5d": 120 * time.Hour, "6d": 144 * time.Hour, "7d": 168 * time.Hour, "8d": 192 * time.Hour}

// historyWindow bounds queries, not retention; no stored data is deleted.
// The longest named range and the from/to window both end at
// store.DetailDays, the summaries' window: retention-days keeps
// rankings for the days 2 to 7 days ago, and the eighth day is the
// one that makes the oldest of those whole.
func historyWindow(v url.Values, now time.Time) (from, to time.Time, err error) {
	now = now.UTC().Truncate(time.Millisecond)
	to = now
	if key := v.Get("range"); v.Has("range") {
		if _, ok := ranges[key]; !ok {
			return from, to, fmt.Errorf("unsupported range; maximum is %dd", store.DetailDays)
		}
	}
	if f, t := v.Get("from"), v.Get("to"); v.Has("from") || v.Has("to") {
		fm, e1 := strconv.ParseInt(f, 10, 64)
		tm, e2 := strconv.ParseInt(t, 10, 64)
		if e1 != nil || e2 != nil || tm <= fm {
			return from, to, errors.New("bad from/to")
		}
		from, to = time.UnixMilli(fm).UTC(), time.UnixMilli(tm).UTC()
	} else {
		key := v.Get("range")
		if key == "" {
			key = "1h"
		}
		d, ok := ranges[key]
		if !ok {
			return from, to, fmt.Errorf("unsupported range; maximum is %dd", store.DetailDays)
		}
		from = now.Add(-d)
	}
	if from.Before(now.Add(-maxHistory)) || to.After(now) || to.Sub(from) > maxHistory {
		return from, to, errors.New("history must be within the last 8 days")
	}
	return
}
