package server

import (
	"net/http"
	"strings"

	"see-also/internal/core"
	"see-also/internal/review"
)

func (rq request) commenter() core.Commenter { return core.Commenter{User: rq.User, Role: rq.Role} }

func (s *Server) handleReviewProposal(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct {
		State  string `json:"state"`
		Commit string `json:"commit"` // the version reviewed
	}
	if !readJSON(w, r, &in) {
		return
	}
	st, err := s.Core.ReviewProposal(r.Context(), rq.WS, rq.User, r.PathValue("id"), in.State, in.Commit)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"review": st})
}

func (s *Server) handleProposalCommit(w http.ResponseWriter, r *http.Request, rq request) {
	var in core.SaveRequest
	if !readJSON(w, r, &in) {
		return
	}
	commit, err := s.Core.SaveToProposal(r.Context(), rq.WS, rq.actor(), r.PathValue("id"), in)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"commit": commit})
}

func (s *Server) handlePropose(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct {
		Title       string
		Description string
		core.SaveRequest
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := s.Core.Propose(r.Context(), rq.WS, rq.actor(), in.Title, in.Description, in.SaveRequest)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"proposal": p})
}

// handleReviewers answers two questions: with ?path=, who reviews those
// paths and whether the person asking needs them; without, the rules file.
func (s *Server) handleReviewers(w http.ResponseWriter, r *http.Request, rq request) {
	if paths := r.URL.Query()["path"]; len(paths) > 0 {
		reqs, needs, err := s.Core.ReviewersOf(r.Context(), rq.WS, rq.User, paths)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"required": reqs, "needs_review": needs})
		return
	}
	rules, err := s.Core.Rules(rq.WS)
	if err != nil {
		fail(w, err)
		return
	}
	repo := s.Core.Repo(rq.WS)
	head, _ := repo.Head(core.MainBranch)
	content := ""
	if head != "" && repo.Exists(head, review.File) {
		b, _ := repo.ReadFile(head, review.File)
		content = string(b)
	}
	if rules.Rules == nil {
		rules.Rules = []review.Rule{}
	}
	if rules.Problems == nil {
		rules.Problems = []review.Problem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": review.File, "content": content, "rules": rules.Rules, "problems": rules.Problems, "commit": head})
}

func (s *Server) handlePutReviewers(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct{ Content string }
	if !readJSON(w, r, &in) {
		return
	}
	content := strings.ReplaceAll(in.Content, "\r\n", "\n")
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	commit, _, err := s.Core.SaveRules(r.Context(), rq.WS, rq.actor(), content)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"commit": commit})
}

// ---- comments --------------------------------------------------------------------------

func (s *Server) handleListThreads(w http.ResponseWriter, r *http.Request, rq request) {
	q := r.URL.Query()
	threads, err := s.Core.Threads(r.Context(), rq.WS, rq.User, q.Get("path"), q.Get("proposal"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"threads": threads})
}

func (s *Server) handleCreateThread(w http.ResponseWriter, r *http.Request, rq request) {
	var in core.NewThread
	if !readJSON(w, r, &in) {
		return
	}
	t, err := s.Core.CreateThread(r.Context(), rq.WS, rq.commenter(), in)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"thread": t})
}

func (s *Server) handleReply(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct{ Body string }
	if !readJSON(w, r, &in) {
		return
	}
	t, err := s.Core.Reply(r.Context(), rq.WS, rq.commenter(), r.PathValue("id"), in.Body)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"thread": t})
}

func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct{ Resolved bool }
	if !readJSON(w, r, &in) {
		return
	}
	t, err := s.Core.Resolve(r.Context(), rq.WS, rq.commenter(), r.PathValue("id"), in.Resolved)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"thread": t})
}

func (s *Server) handleEditComment(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct{ Body string }
	if !readJSON(w, r, &in) {
		return
	}
	t, err := s.Core.EditComment(r.Context(), rq.WS, rq.commenter(), r.PathValue("id"), in.Body)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"thread": t})
}

func (s *Server) handleDeleteComment(w http.ResponseWriter, r *http.Request, rq request) {
	t, err := s.Core.DeleteComment(r.Context(), rq.WS, rq.commenter(), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"thread": t})
}

func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request, rq request) {
	in, err := s.Core.Inbox(r.Context(), rq.WS, rq.User)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

// handleMentionable lists who a comment here can mention.
func (s *Server) handleMentionable(w http.ResponseWriter, r *http.Request, rq request) {
	people, err := s.Core.Mentionable(r.Context(), rq.WS)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"people": people})
}
