package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vladtrc/drevo/internal/archive"
)

func TestRouterEndpoints(t *testing.T) {
	wd, _ := os.Getwd()
	root := filepath.Clean(filepath.Join(wd, "..", ".."))
	arch, err := archive.Load(root)
	if err != nil {
		t.Fatalf("Load archive: %v", err)
	}
	h := NewRouter(ServerOptions{Root: root})

	// 1. Health
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/health status = %d", rec.Code)
	}

	// 2. Archive JSON
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/archive", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/archive status = %d", rec.Code)
	}
	var data archive.SiteData
	if err := json.Unmarshal(rec.Body.Bytes(), &data); err != nil {
		t.Fatalf("invalid JSON from /api/archive: %v", err)
	}
	if data.Meta.Proband != arch.Config.Proband || data.Counts.Total != len(arch.People) {
		t.Fatalf("unexpected archive payload: proband=%s (want %s) total=%d (want %d)",
			data.Meta.Proband, arch.Config.Proband, data.Counts.Total, len(arch.People))
	}

	// 3. GEDCOM download
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/family.ged?public=1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "0 HEAD") {
		t.Fatalf("GET /family.ged failed: %d", rec.Code)
	}

	// 4. Path traversal protection
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/files/.git/config", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for .git/config, got %d", rec.Code)
	}

	// 5. Embedded SolidJS index.html
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<!DOCTYPE html>") {
		t.Fatalf("GET / failed: %d", rec.Code)
	}
}
