package reports

import (
	"archive/zip"
	"bytes"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"

	"github.com/crew/online-pos/backend/internal/httpx"
)

// subReport is one tab's report, run in-process and captured for the zip.
type subReport struct {
	fn    http.HandlerFunc
	extra url.Values // extra query params this report needs, e.g. daily bills' mode=all
}

var filenameRe = regexp.MustCompile(`filename="([^"]+)"`)

// ExportAll bundles every report tab's CSV, for the same from/to range, into one zip.
// It calls the existing handlers in-process (no query logic duplicated) and reuses the
// filenames they already set via reply(), so each entry matches what "Download CSV" would give.
func (h *Handler) ExportAll(w http.ResponseWriter, r *http.Request) {
	d, ok := parseRange(w, r)
	if !ok {
		return
	}
	subs := []subReport{
		{h.Summary, nil},
		{h.Register, url.Values{"mode": {"all"}}},
		{h.Items, nil},
		{h.Payments, nil},
		{h.GST, nil},
		{h.Hourly, nil},
		{h.Staff, nil},
		{h.Shifts, nil},
		{h.Discounts, nil},
		{h.Profit, nil},
	}
	zipped, err := zipReports(r, d, subs)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="sales-export_%s_to_%s.zip"`, d.FromS(), d.ToS()))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(zipped)
}

// zipReports runs each sub-report in-process against its own from/to/extra query (cloned from r,
// so auth/outlet context carries over) and bundles the CSV each one would produce into one zip.
// Built fully in memory first: a failing sub-report returns an error instead of a partial zip.
func zipReports(r *http.Request, d dateRange, subs []subReport) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, s := range subs {
		q := url.Values{"from": {d.FromS()}, "to": {d.ToS()}, "format": {"csv"}}
		maps.Copy(q, s.extra)
		sub := r.Clone(r.Context())
		sub.URL = &url.URL{Path: r.URL.Path, RawQuery: q.Encode()}
		rec := httptest.NewRecorder()
		s.fn(rec, sub)
		if rec.Code != http.StatusOK {
			return nil, fmt.Errorf("export sub-report failed with status %d: %s", rec.Code, rec.Body.String())
		}
		name := "report.csv"
		if m := filenameRe.FindStringSubmatch(rec.Header().Get("Content-Disposition")); m != nil {
			name = m[1]
		}
		fw, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write(rec.Body.Bytes()); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
