package httpapi

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/vladtrc/drevo/internal/archive"
	"github.com/vladtrc/drevo/internal/webui"
)

type ServerOptions struct {
	Root          string
	PublicOnly    bool
	BloodlineOnly bool
	Logger        *slog.Logger
}

func NewRouter(opts ServerOptions) http.Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	absRoot, _ := filepath.Abs(opts.Root)

	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	mux.HandleFunc("GET /api/archive", func(w http.ResponseWriter, r *http.Request) {
		a, err := archive.Load(absRoot)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		pub := opts.PublicOnly || r.URL.Query().Get("public") == "1"
		bl := opts.BloodlineOnly || r.URL.Query().Get("bloodline") == "1"
		data := archive.BuildSiteData(a, archive.SiteOptions{
			PublicOnly:    pub,
			BloodlineOnly: bl,
			URLPrefix:     "/files/",
			GedcomURL:     "/family.ged",
		})
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(data)
	})

	mux.HandleFunc("GET /family.ged", func(w http.ResponseWriter, r *http.Request) {
		a, err := archive.Load(absRoot)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		pub := opts.PublicOnly || r.URL.Query().Get("public") == "1"
		bl := opts.BloodlineOnly || r.URL.Query().Get("bloodline") == "1"
		ged, _, _ := archive.ExportGEDCOM(a, pub, bl)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="family.ged"`)
		_, _ = w.Write([]byte(ged))
	})

	// Safe file serving for scans, documents and letter templates
	mux.HandleFunc("GET /files/{path...}", func(w http.ResponseWriter, r *http.Request) {
		rel := filepath.Clean(r.PathValue("path"))
		if strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".git") {
			http.NotFound(w, r)
			return
		}
		allowed := strings.HasPrefix(rel, "people/") ||
			strings.HasPrefix(rel, "unclassified/") ||
			strings.HasPrefix(rel, ".agents/") ||
			strings.HasPrefix(rel, "context/requests/") ||
			strings.HasPrefix(rel, "research/")
		if !allowed {
			http.NotFound(w, r)
			return
		}
		full := filepath.Join(absRoot, filepath.FromSlash(rel))
		if !strings.HasPrefix(full, absRoot+string(filepath.Separator)) {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, full)
	})

	// Embedded SolidJS SPA
	distFS, err := fs.Sub(webui.Dist, "dist")
	if err != nil {
		panic(err)
	}
	fileServer := http.FileServer(http.FS(distFS))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if f, err := distFS.Open(p); err == nil {
				_ = f.Close()
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		indexBytes, err := fs.ReadFile(distFS, "index.html")
		if err != nil {
			http.Error(w, "SolidJS UI build missing (run make build-web)", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(indexBytes)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		mux.ServeHTTP(w, r)
		logger.Info("http", "method", r.Method, "path", r.URL.Path, "dur", time.Since(start).Round(time.Millisecond).String())
	})
}
