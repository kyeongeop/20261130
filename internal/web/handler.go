// Package web exposes the key rotation console over HTTP. The page renders
// short fingerprints only; raw key material is never sent to the browser.
package web

import (
	"embed"
	"encoding/json"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"keyrotator/internal/importer"
	"keyrotator/internal/inventory"
)

//go:embed templates/*.html
var templateFS embed.FS

// Handler wires the repository and importer to HTTP routes.
type Handler struct {
	repo       *inventory.Repository
	importer   *importer.Importer
	fixtureDir string
	templates  *template.Template
}

// New builds a Handler and registers its routes on the given mux.
func New(mux *http.ServeMux, repo *inventory.Repository, imp *importer.Importer, fixtureDir string) *Handler {
	handler := &Handler{
		repo:       repo,
		importer:   imp,
		fixtureDir: fixtureDir,
		templates:  template.Must(template.ParseFS(templateFS, "templates/*.html")),
	}
	mux.HandleFunc("GET /", handler.index)
	mux.HandleFunc("POST /import", handler.importConfigs)
	mux.HandleFunc("POST /keys/{id}/touch", handler.touch)
	mux.HandleFunc("GET /api/keys", handler.apiKeys)
	return handler
}

type pageData struct {
	Keys   []inventory.View
	Notice string
	Total  int
}

func (h *Handler) index(w http.ResponseWriter, r *http.Request) {
	records, err := h.repo.List()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	views := make([]inventory.View, 0, len(records))
	for _, record := range records {
		views = append(views, record.View())
	}
	data := pageData{
		Keys:   views,
		Notice: r.URL.Query().Get("notice"),
		Total:  len(views),
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.templates.ExecuteTemplate(w, "index.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *Handler) importConfigs(w http.ResponseWriter, r *http.Request) {
	report, err := h.importer.ImportDir(h.fixtureDir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	notice := "已导入 " + strconv.Itoa(report.Upserted) + " 条密钥记录，来自 " +
		strconv.Itoa(len(report.Files)) + " 个服务配置文件"
	http.Redirect(w, r, "/?notice="+url.QueryEscape(notice), http.StatusSeeOther)
}

func (h *Handler) touch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	accessed := time.Now().UTC().Format("2006-01-02 15:04:05 MST")
	if err := h.repo.TouchLastAccessed(id, accessed); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	http.Redirect(w, r, "/?notice="+url.QueryEscape("已更新最后访问时间"),
		http.StatusSeeOther)
}

func (h *Handler) apiKeys(w http.ResponseWriter, r *http.Request) {
	records, err := h.repo.List()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	views := make([]inventory.View, 0, len(records))
	for _, record := range records {
		views = append(views, record.View())
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(views); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
