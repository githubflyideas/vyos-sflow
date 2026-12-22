package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
)

// logo serves the embedded artwork, which is transparent so it sits on
// any header or page colour with no box around it. There are light and
// dark variants: the dark one lightens the green lettering for the dark
// header bar and dark themes, leaving the orange and blue close to their
// light-theme colours.
//
// The artwork only changes with the program, so it is cached for a day
// and revalidated by ETag after that instead of being sent in full on
// every page load.
func (s *Server) logo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox")
	// the header uses the wide one, the artwork and the name side by side
	name := "logo.svg"
	if r.URL.Query().Get("wide") == "1" {
		name = "logo-wide.svg"
	}
	b, err := fs.ReadFile(s.Static, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if r.URL.Query().Get("dark") == "1" {
		// the shipped dark artwork; the filter is the fallback for a
		// static set without it
		if dark, err := fs.ReadFile(s.Static, strings.TrimSuffix(name, ".svg")+"-dark.svg"); err == nil {
			b = dark
		} else {
			b = darkLogo(b)
		}
	}
	sum := sha256.Sum256(b)
	etag := `"` + hex.EncodeToString(sum[:]) + `"`
	w.Header().Set("Cache-Control", "public, max-age=86400, must-revalidate")
	w.Header().Set("ETag", etag)
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	if r.Method != http.MethodHead {
		w.Write(b)
	}
}

// darkLogo inserts the dark-theme filter into an SVG document. Anything
// that is not recognisably an SVG element is returned unchanged.
func darkLogo(b []byte) []byte {
	i := bytes.IndexByte(b, '>')
	if i < 0 || !bytes.HasPrefix(bytes.TrimSpace(b), []byte("<svg")) {
		return b
	}
	style := []byte(`<style>image{filter:invert(1) hue-rotate(180deg)}</style>`)
	out := make([]byte, 0, len(b)+len(style))
	out = append(out, b[:i+1]...)
	out = append(out, style...)
	out = append(out, b[i+1:]...)
	return out
}

// etagMatches reports whether an If-None-Match value matches etag,
// accepting the list, weak-validator and "*" forms.
func etagMatches(header, etag string) bool {
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == "*" || candidate == etag {
			return true
		}
	}
	return false
}
