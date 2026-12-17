package server

import "net/http"

// The Scratchpad: notes anyone who can open the workspace may write, before
// they are moved into the pages (internal/core/scratch.go).

// writes refuses a token that may only read or propose: the Scratchpad is
// open to viewers, so the role check alone would let such a token write.
func writes(w http.ResponseWriter, r *http.Request) bool {
	if scope, _ := r.Context().Value(scopeKey).(string); scope != "write" {
		writeError(w, http.StatusForbidden, "forbidden", "this token may not make changes here; use one with the scope \"write\"")
		return false
	}
	return true
}

func (s *Server) handleListScratch(w http.ResponseWriter, r *http.Request, rq request) {
	notes, err := s.Core.ScratchNotes(r.Context(), rq.WS)
	if err != nil {
		fail(w, err)
		return
	}
	folders, err := s.Core.ScratchFolders(r.Context(), rq.WS, notes)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"notes": notes, "folders": folders})
}

func (s *Server) handleCreateScratch(w http.ResponseWriter, r *http.Request, rq request) {
	if !writes(w, r) {
		return
	}
	var in struct{ Title, Folder string }
	if !readJSON(w, r, &in) {
		return
	}
	n, err := s.Core.CreateScratchNote(r.Context(), rq.WS, rq.User, in.Folder, in.Title)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

func (s *Server) handleGetScratch(w http.ResponseWriter, r *http.Request, rq request) {
	n, err := s.Core.ScratchNote(r.Context(), rq.WS, r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) handlePutScratch(w http.ResponseWriter, r *http.Request, rq request) {
	if !writes(w, r) {
		return
	}
	var in struct{ Content string }
	if !readJSON(w, r, &in) {
		return
	}
	n, err := s.Core.SaveScratchNote(r.Context(), rq.WS, rq.User, r.PathValue("id"), in.Content)
	if err != nil {
		fail(w, err)
		return
	}
	n.Content = ""
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) handleDeleteScratch(w http.ResponseWriter, r *http.Request, rq request) {
	if !writes(w, r) {
		return
	}
	if err := s.Core.DeleteScratchNote(r.Context(), rq.WS, rq.User, r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMoveScratch(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct {
		Path    string `json:"path"`
		Message string `json:"message"`
		Propose bool   `json:"propose"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	res, err := s.Core.MoveScratchNote(r.Context(), rq.WS, rq.actor(), r.PathValue("id"), in.Path, in.Message, in.Propose)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

// handlePatchScratch puts a note in another folder.
func (s *Server) handlePatchScratch(w http.ResponseWriter, r *http.Request, rq request) {
	if !writes(w, r) {
		return
	}
	var in struct{ Folder string }
	if !readJSON(w, r, &in) {
		return
	}
	n, err := s.Core.MoveScratchNoteToFolder(r.Context(), rq.WS, rq.User, r.PathValue("id"), in.Folder)
	if err != nil {
		fail(w, err)
		return
	}
	n.Content = ""
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) handleCreateScratchFolder(w http.ResponseWriter, r *http.Request, rq request) {
	if !writes(w, r) {
		return
	}
	var in struct{ Path string }
	if !readJSON(w, r, &in) {
		return
	}
	p, err := s.Core.CreateScratchFolder(r.Context(), rq.WS, rq.User, in.Path)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"path": p})
}

func (s *Server) handleRenameScratchFolder(w http.ResponseWriter, r *http.Request, rq request) {
	if !writes(w, r) {
		return
	}
	var in struct{ From, To string }
	if !readJSON(w, r, &in) {
		return
	}
	p, err := s.Core.RenameScratchFolder(r.Context(), rq.WS, rq.User, in.From, in.To)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": p})
}

func (s *Server) handleDeleteScratchFolder(w http.ResponseWriter, r *http.Request, rq request) {
	if !writes(w, r) {
		return
	}
	if err := s.Core.DeleteScratchFolder(r.Context(), rq.WS, rq.User, r.URL.Query().Get("path")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
