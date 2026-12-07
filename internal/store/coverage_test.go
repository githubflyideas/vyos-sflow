package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Minutes with nothing recorded are a gap in the chart (null), not
// traffic of zero, and the period is marked partial. Minutes with data
// keep their numbers, zero where a series had none.
func TestSilentMinutesAreGapsNotZero(t *testing.T) {
	s := chartStore(t)
	begin := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Minute)
	var rows []Row
	for m := 0; m < 40; m++ {
		if m >= 10 && m < 30 {
			continue // twenty silent minutes
		}
		rows = append(rows, flowRow(begin.Add(time.Duration(m)*time.Minute), 750000))
	}
	if err := s.AppendRows(rows); err != nil {
		t.Fatal(err)
	}
	q := Query{From: begin, To: begin.Add(40 * time.Minute)}
	for name, get := range map[string]func() (*Series, error){
		"app":   func() (*Series, error) { return s.SeriesByApp(q, 8) },
		"proto": func() (*Series, error) { return s.SeriesBy(q, "proto", "wire", 8) },
		"total": func() (*Series, error) { return s.TotalSeries(q) },
	} {
		se, err := get()
		if err != nil {
			t.Fatal(err)
		}
		if !se.Partial {
			t.Errorf("%s: period with a silent gap not marked partial", name)
		}
		if len(se.Values) != 1 || len(se.Values[0]) != 40 {
			t.Fatalf("%s: values shape %d series", name, len(se.Values))
		}
		for i, v := range se.Values[0] {
			switch {
			case i >= 10 && i < 30:
				if v != nil {
					t.Errorf("%s: silent minute %d drawn as %v, want null", name, i, *v)
				}
			default:
				if v == nil || *v != 100000 {
					t.Errorf("%s: minute %d = %v, want 100000", name, i, v)
				}
			}
		}
	}
	if partial, err := s.Partial(q); err != nil || !partial {
		t.Errorf("Partial over the gap = %v, %v; want true", partial, err)
	}
	// the wire form carries nulls, as the 120-day chart's does
	se, err := s.SeriesByApp(q, 8)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(se)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"values":[[100000,100000,100000,100000,100000,100000,100000,100000,100000,100000,null,null`) {
		t.Errorf("series JSON does not carry null gaps: %s", b)
	}
	if !strings.Contains(string(b), `"partial":true`) {
		t.Errorf("series JSON lacks the partial mark: %s", b)
	}
}

// A period every minute of which has data is not partial and has no
// gaps; a filtered series keeps its true zeros where other traffic
// covers the minute.
func TestCoveredPeriodIsNotPartial(t *testing.T) {
	s := chartStore(t)
	begin := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Minute)
	var rows []Row
	for m := 0; m < 30; m++ {
		rows = append(rows, flowRow(begin.Add(time.Duration(m)*time.Minute), 750000))
		if m < 10 {
			r := flowRow(begin.Add(time.Duration(m)*time.Minute), 75000)
			r.App = "DNS"
			rows = append(rows, r)
		}
	}
	if err := s.AppendRows(rows); err != nil {
		t.Fatal(err)
	}
	q := Query{From: begin, To: begin.Add(30 * time.Minute)}
	se, err := s.SeriesByApp(q, 8)
	if err != nil {
		t.Fatal(err)
	}
	if se.Partial {
		t.Error("fully covered period marked partial")
	}
	for _, vals := range se.Values {
		for i, v := range vals {
			if v == nil {
				t.Errorf("covered minute %d is null", i)
			}
		}
	}
	if partial, err := s.Partial(q); err != nil || partial {
		t.Errorf("Partial over covered period = %v, %v; want false", partial, err)
	}
	// DNS only in the first ten minutes, HTTPS throughout: filtered to
	// DNS the later minutes are a true zero, not a gap
	qf := q
	qf.Filters = []Filter{{Field: "app", Value: "DNS"}}
	se, err = s.SeriesByApp(qf, 8)
	if err != nil {
		t.Fatal(err)
	}
	if se.Partial {
		t.Error("filtered covered period marked partial")
	}
	if len(se.Values) != 1 {
		t.Fatalf("filtered series %v", se.Names)
	}
	for i, v := range se.Values[0] {
		if v == nil {
			t.Errorf("filtered minute %d null, want a number", i)
		} else if i >= 10 && *v != 0 {
			t.Errorf("filtered minute %d = %v, want true zero", i, *v)
		}
	}
	// a period reaching back before the data begins is partial
	qb := Query{From: begin.Add(-time.Hour), To: begin.Add(30 * time.Minute)}
	if partial, err := s.Partial(qb); err != nil || !partial {
		t.Errorf("Partial before the data = %v, %v; want true", partial, err)
	}
}
