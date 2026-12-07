package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

func TestLogoUsesOnlyEmbeddedDefault(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "logo.svg")
	if err := os.WriteFile(legacy, []byte("custom brand"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &Server{DataDir: dir, Static: fstest.MapFS{"logo.svg": {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><title>default</title><image href="data:image/png;base64,AA=="/></svg>`)}}}
	w := httptest.NewRecorder()
	s.logo(w, httptest.NewRequest("GET", "/logo?dark=1", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "default") || strings.Contains(w.Body.String(), "custom brand") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("logo security headers missing")
	}
	if b, err := os.ReadFile(legacy); err != nil || string(b) != "custom brand" {
		t.Fatalf("legacy logo modified: %s %v", b, err)
	}
}

// The shipped artwork is a raster image inside an SVG, with no fill to
// recolour: the dark variant must still differ from the light one, and
// both must cache with an ETag instead of being resent in full.
func TestLogoDarkVariantAndCaching(t *testing.T) {
	s := &Server{Static: fstest.MapFS{"logo.svg": {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><image href="data:image/png;base64,AA=="/></svg>`)}}}
	get := func(url string, headers map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", url, nil)
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		s.logo(w, r)
		return w
	}
	light := get("/logo", nil)
	dark := get("/logo?dark=1", nil)
	if light.Code != 200 || dark.Code != 200 {
		t.Fatalf("light %d dark %d", light.Code, dark.Code)
	}
	if light.Body.String() == dark.Body.String() || !strings.Contains(dark.Body.String(), "filter:invert(1) hue-rotate(180deg)") {
		t.Fatalf("dark logo is not a dark variant: %s", dark.Body)
	}
	for _, w := range []*httptest.ResponseRecorder{light, dark} {
		if got := w.Header().Get("Cache-Control"); got != "public, max-age=86400, must-revalidate" {
			t.Errorf("Cache-Control %q", got)
		}
		if w.Header().Get("ETag") == "" || w.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) {
			t.Errorf("ETag %q Content-Length %q for %d bytes", w.Header().Get("ETag"), w.Header().Get("Content-Length"), w.Body.Len())
		}
	}
	if light.Header().Get("ETag") == dark.Header().Get("ETag") {
		t.Fatal("light and dark logos share an ETag")
	}
	etag := dark.Header().Get("ETag")
	for _, inm := range []string{etag, "W/" + etag, `"other", ` + etag, "*"} {
		w := get("/logo?dark=1", map[string]string{"If-None-Match": inm})
		if w.Code != http.StatusNotModified || w.Body.Len() != 0 || w.Header().Get("ETag") != etag {
			t.Errorf("If-None-Match %q: %d, %d bytes, ETag %q", inm, w.Code, w.Body.Len(), w.Header().Get("ETag"))
		}
	}
	if w := get("/logo?dark=1", map[string]string{"If-None-Match": `"stale"`}); w.Code != 200 || w.Body.Len() == 0 {
		t.Errorf("stale ETag: %d, %d bytes", w.Code, w.Body.Len())
	}
}
