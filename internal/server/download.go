package server

import (
	"archive/zip"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"see-also/internal/core"
)

// Downloads of more than one file at a time: a folder of the pages (or the
// whole workspace) and the Scratchpad, as zips, and a Scratchpad note. A
// single page or file is /raw/...?download=1.

// attachment sets the headers of a file the browser saves rather than shows.
func attachment(w http.ResponseWriter, name, contentType string) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
}

// compressed: kinds whose files are compressed already, stored in the zip as they are.
var compressed = map[string]bool{"image": true, "video": true, "pdf": true, "office": true}

// handleArchive sends a folder of the pages, every file in it and below it, as a zip; no path is the whole workspace.
func (s *Server) handleArchive(w http.ResponseWriter, r *http.Request, rq request) {
	folder := strings.Trim(r.URL.Query().Get("path"), "/")
	commit, files, err := s.Core.FolderFiles(r.Context(), rq.WS, r.URL.Query().Get("ref"), folder)
	if err != nil {
		fail(w, err)
		return
	}
	// The zip holds one folder named after what was downloaded.
	top := path.Base(folder)
	if folder == "" {
		top = rq.WS.Slug
	}
	parent := ""
	if folder != "" {
		parent = path.Dir(folder)
	}
	attachment(w, top+".zip", "application/zip")
	zw := zip.NewWriter(w)
	for _, f := range files {
		name := f.Path
		if parent != "." && parent != "" {
			name = strings.TrimPrefix(f.Path, parent+"/")
		}
		if folder == "" {
			name = path.Join(top, f.Path)
		}
		if err := s.addToZip(r, zw, rq, commit, f, name); err != nil {
			// The headers are gone: all that can be done is to stop, which leaves a broken zip the browser reports.
			slog.Error("download of a folder failed", "workspace", rq.WS.Slug, "file", f.Path, "error", err)
			return
		}
	}
	zw.Close()
}

func (s *Server) addToZip(r *http.Request, zw *zip.Writer, rq request, commit string, f core.TreeEntry, name string) error {
	file, err := s.Core.Open(r.Context(), rq.WS, commit, f.Path)
	if err != nil {
		return err
	}
	defer file.Close()
	method := zip.Deflate
	if compressed[f.Kind] || file.Media {
		method = zip.Store
	}
	out, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: time.Now()})
	if err != nil {
		return err
	}
	_, err = io.Copy(out, file)
	return err
}

// handleDownloadScratch sends a Scratchpad note as a Markdown file.
func (s *Server) handleDownloadScratch(w http.ResponseWriter, r *http.Request, rq request) {
	n, err := s.Core.ScratchNote(r.Context(), rq.WS, r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	attachment(w, core.FileName(n.Title, "Untitled note")+".md", "text/markdown; charset=utf-8")
	io.WriteString(w, n.Content)
}

// handleScratchArchive sends the notes of a Scratchpad folder, or of all of it, as a zip of Markdown files.
func (s *Server) handleScratchArchive(w http.ResponseWriter, r *http.Request, rq request) {
	folder := r.URL.Query().Get("folder")
	notes, err := s.Core.ScratchFiles(r.Context(), rq.WS, folder)
	if err != nil {
		fail(w, err)
		return
	}
	top := "Scratchpad"
	if f := strings.Trim(strings.TrimSpace(folder), "/"); f != "" {
		top = core.FileName(path.Base(f), "Scratchpad")
	}
	attachment(w, top+".zip", "application/zip")
	zw := zip.NewWriter(w)
	for _, n := range notes {
		out, err := zw.CreateHeader(&zip.FileHeader{Name: path.Join(top, n.Name), Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return
		}
		io.WriteString(out, n.Content)
	}
	zw.Close()
}
