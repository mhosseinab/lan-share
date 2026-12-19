package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strings"
)

//go:embed web/*
var webFiles embed.FS
var page = template.Must(template.ParseFS(webFiles, "web/index.html"))

type fileView struct{ Name, Size, Date, URL string }
type pageData struct {
	Files                      []fileView
	Links                      []endpoint
	Local, ReadOnly, Protected bool
	Folder                     string
}

type app struct {
	config config
	store  storage
	policy networkPolicy
	open   func(string) error
	stop   func()
}

func (a app) handler() http.Handler {
	return a.policy.protect(http.HandlerFunc(a.route))
}

func (a app) route(w http.ResponseWriter, r *http.Request) {
	base := a.config.basePath()
	if !strings.HasPrefix(r.URL.Path, base) {
		http.NotFound(w, r)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, base)
	local := a.policy.isLocal(peer(r))
	switch {
	case path == "" && r.Method == http.MethodGet:
		a.index(w, local)
	case path == "assets/style.css" && r.Method == http.MethodGet:
		serveAsset(w, "style.css", "text/css; charset=utf-8")
	case path == "assets/app.js" && r.Method == http.MethodGet:
		serveAsset(w, "app.js", "text/javascript; charset=utf-8")
	case path == "upload" && r.Method == http.MethodPost:
		if a.config.readOnly {
			http.Error(w, "Uploads disabled", http.StatusForbidden)
			return
		}
		a.upload(w, r)
	case path == "folder" && r.Method == http.MethodPost && local:
		if err := a.open(a.store.dir); err != nil {
			http.Error(w, "Could not open folder", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case path == "stop" && r.Method == http.MethodPost && local:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "Sharing stopped. Your files are still saved.")
		a.stop()
	case strings.HasPrefix(path, "file/") && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		a.download(w, r, strings.TrimPrefix(path, "file/"))
	default:
		http.NotFound(w, r)
	}
}

func serveAsset(w http.ResponseWriter, name, contentType string) {
	data, err := webFiles.ReadFile("web/" + name)
	if err != nil {
		http.Error(w, "Asset unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(data)
}

func (a app) index(w http.ResponseWriter, local bool) {
	files, err := a.store.list()
	if err != nil {
		http.Error(w, "Cannot read shared folder", http.StatusInternalServerError)
		return
	}
	data := pageData{Links: a.policy.links, Local: local, ReadOnly: a.config.readOnly, Protected: a.config.token != ""}
	if local {
		data.Folder = a.store.dir
	}
	for _, f := range files {
		data.Files = append(data.Files, fileView{f.name, humanSize(f.info.Size()), f.info.ModTime().Format("02 Jan 2006, 15:04"), "file/" + url.PathEscape(f.name)})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := page.Execute(w, data); err != nil {
		log.Printf("Render page: %v", err)
	}
}

func (a app) download(w http.ResponseWriter, r *http.Request, name string) {
	f, info, err := a.store.open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	http.ServeContent(w, r, name, info.ModTime(), f)
}

type uploadResult struct {
	Saved  []string `json:"saved"`
	Errors []string `json:"errors"`
}

func (a app) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, a.config.maxUpload)
	defer r.Body.Close()
	reader, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "Expected multipart upload", http.StatusBadRequest)
		return
	}
	result := uploadResult{Saved: []string{}, Errors: []string{}}
	status := http.StatusOK
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			status = uploadErrorStatus(err)
			result.Errors = append(result.Errors, "Upload interrupted or exceeds request limit")
			break
		}
		name := part.FileName()
		// Reject raw path separators, rather than relying on multipart's basename stripping.
		_, params, parseErr := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		if parseErr != nil || part.FormName() != "files" || !safeName(name) || !safeName(params["filename"]) {
			status = http.StatusBadRequest
			result.Errors = append(result.Errors, "Invalid filename or form field")
			break
		}
		saved, err := a.store.save(name, part)
		if err != nil {
			status = uploadErrorStatus(err)
			result.Errors = append(result.Errors, "Could not save "+name)
			log.Printf("Upload failed: %v", err)
			break
		}
		result.Saved = append(result.Saved, saved)
		_ = part.Close()
	}
	if len(result.Saved) == 0 && len(result.Errors) == 0 {
		status = http.StatusBadRequest
		result.Errors = append(result.Errors, "No files provided")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}

func uploadErrorStatus(err error) int {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}

func humanSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	v := float64(n)
	for _, unit := range []string{"KiB", "MiB", "GiB", "TiB"} {
		v /= 1024
		if v < 1024 || unit == "TiB" {
			return fmt.Sprintf("%.1f %s", v, unit)
		}
	}
	return ""
}
