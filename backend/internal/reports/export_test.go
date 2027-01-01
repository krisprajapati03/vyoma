package reports

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// csvStub mimics what reply() writes for format=csv: a body plus a Content-Disposition filename.
func csvStub(name, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}
}

func TestZipReportsBundlesEveryEntry(t *testing.T) {
	d := dateRange{}
	d.From, _ = parseDay("2026-06-01")
	d.To, _ = parseDay("2026-06-30")
	subs := []subReport{
		{csvStub("sales-summary_2026-06-01_to_2026-06-30.csv", "a,b\n1,2\n"), nil},
		{csvStub("daily-bills-all_2026-06-01_to_2026-06-30.csv", "x,y\n3,4\n"), url.Values{"mode": {"all"}}},
	}
	out, err := zipReports(httptest.NewRequest("GET", "/reports/export?from=2026-06-01&to=2026-06-30", nil), d, subs)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatalf("not a valid zip: %v", err)
	}
	if len(zr.File) != len(subs) {
		t.Fatalf("got %d entries, want %d", len(zr.File), len(subs))
	}
	want := map[string]string{
		"sales-summary_2026-06-01_to_2026-06-30.csv":      "a,b\n1,2\n",
		"daily-bills-all_2026-06-01_to_2026-06-30.csv":    "x,y\n3,4\n",
	}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var body bytes.Buffer
		if _, err := body.ReadFrom(rc); err != nil {
			t.Fatal(err)
		}
		rc.Close()
		if got, ok := want[f.Name]; !ok || got != body.String() {
			t.Errorf("entry %q = %q, not expected", f.Name, body.String())
		}
	}
}

func TestZipReportsAbortsOnFailingSubReport(t *testing.T) {
	d := dateRange{}
	d.From, _ = parseDay("2026-06-01")
	d.To, _ = parseDay("2026-06-30")
	subs := []subReport{
		{csvStub("ok.csv", "fine\n"), nil},
		{func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) }, nil},
	}
	if _, err := zipReports(httptest.NewRequest("GET", "/reports/export", nil), d, subs); err == nil {
		t.Fatal("want an error when a sub-report fails, got nil")
	}
}

func TestExportAllBadRange(t *testing.T) {
	h := &Handler{}
	w := httptest.NewRecorder()
	h.ExportAll(w, httptest.NewRequest("GET", "/reports/export?from=2026-10-03&to=2026-10-01", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}
