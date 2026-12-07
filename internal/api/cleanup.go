package api

import (
	"encoding/json"
	"errors"
	"github.com/githubflyideas/vyos-sflow/internal/store"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// getCleanup offers only full flow-history deletion. Accounts, configuration,
// stream identity and unrelated legacy business data survive.
func (s *Server) getCleanup(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		fail(w, errors.New("cleanup does not accept query parameters"))
		return
	}
	all := s.Store.PurgeSizeBefore(time.Time{})
	u := s.Store.Usage()
	exps, _ := s.Store.StoredExporters()
	if exps == nil {
		exps = []store.StoredExporter{}
	}
	out := map[string]any{"all": true, "estimate": all, "disk_bytes": u.DiskBytes, "oldest": u.Oldest, "exporters": exps}
	if s.Col != nil {
		out["stream"] = s.Col.StreamStatus()
	}
	writeJSON(w, http.StatusOK, out)
}

// postReleaseDevice frees the one device's place: the next device to send
// sFlow becomes the one accepted. Stored data is not touched.
func (s *Server) postReleaseDevice(w http.ResponseWriter, r *http.Request) {
	typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if typ != "application/json" {
		apiError(w, http.StatusBadRequest, "json_required")
		return
	}
	var in struct {
		Confirm bool `json:"confirm"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in); err != nil || !in.Confirm {
		apiError(w, http.StatusBadRequest, "confirm_required")
		return
	}
	if s.Col == nil {
		apiError(w, http.StatusConflict, "fixed")
		return
	}
	was, err := s.Col.Release()
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]string{}
	if was.IsValid() {
		out["released"] = was.String()
		audit(r, "accepted UDP source released", "source_address", was)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) postCleanup(w http.ResponseWriter, r *http.Request) {
	if err := validateCleanupRequest(r); err != nil {
		fail(w, err)
		return
	}
	disk := s.Store.Usage().DiskBytes
	var done store.PurgeSize
	var err error
	clearHistory := func() error {
		if s.Pipe != nil {
			// Synchronize queue admission, buffered state and in-flight writes.
			done, err = s.Pipe.Purge(time.Time{})
		} else {
			done, err = s.Store.PurgeBefore(time.Time{})
		}
		return err
	}
	if s.Col != nil {
		// Take the collector lock first, matching Handle -> Submit. Holding a
		// pipeline lock while acquiring the collector would invert this order.
		err = s.Col.ClearHistory(clearHistory)
	} else {
		err = clearHistory()
	}
	if err != nil {
		fail(w, err)
		return
	}
	done.Bytes = max(0, disk-s.Store.Usage().DiskBytes)
	audit(r, "all flow history deleted", "records", done.Rows)
	writeJSON(w, http.StatusOK, done)
}

// postPurgeExporter deletes all flow records of one device, for a device
// whose data should not be there (forged or broken exports). It asks for
// the device's address and an explicit confirmation.
func (s *Server) postPurgeExporter(w http.ResponseWriter, r *http.Request) {
	typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if typ != "application/json" {
		apiError(w, http.StatusBadRequest, "json_required")
		return
	}
	var in struct {
		Exporter string `json:"exporter"`
		Confirm  bool   `json:"confirm"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in); err != nil || !in.Confirm {
		apiError(w, http.StatusBadRequest, "confirm_required")
		return
	}
	a, err := netip.ParseAddr(strings.TrimSpace(in.Exporter))
	if err != nil {
		apiError(w, http.StatusBadRequest, "bad_exporter")
		return
	}
	disk := s.Store.Usage().DiskBytes
	var done store.PurgeSize
	if s.Pipe != nil {
		done, err = s.Pipe.PurgeExporter(a.Unmap().String())
	} else {
		done, err = s.Store.PurgeExporter(a.Unmap().String())
	}
	if err != nil {
		fail(w, err)
		return
	}
	done.Bytes = max(0, disk-s.Store.Usage().DiskBytes)
	audit(r, "exporter flow records deleted", "exporter", a.Unmap(), "records", done.Rows)
	writeJSON(w, http.StatusOK, done)
}
