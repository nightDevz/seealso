package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"see-also/internal/core"
	"see-also/internal/media"
	"see-also/internal/store"
)

// The Git LFS API (https://github.com/git-lfs/git-lfs/blob/main/docs/api),
// so that a clone with git lfs installed downloads the large files that git
// only holds pointers to, and can push new ones. It uses the same sign-in as
// git itself and the same media store as uploads in the browser.

const lfsType = "application/vnd.git-lfs+json"

type lfsObject struct {
	OID     string                `json:"oid"`
	Size    int64                 `json:"size"`
	Actions map[string]*lfsAction `json:"actions,omitempty"`
	Error   *lfsError             `json:"error,omitempty"`
}

type lfsAction struct {
	Href   string            `json:"href"`
	Header map[string]string `json:"header,omitempty"`
}

type lfsError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func lfsFail(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", lfsType)
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"message": message})
}

func (s *Server) serveLFS(w http.ResponseWriter, r *http.Request, ws *store.Workspace, user *store.User, scope, role, sub string) {
	canWrite := roleRank[role] >= roleRank["editor"] && scope == "write"
	base := s.Cfg.PublicURL + "/git/" + ws.Slug + ".git/info/lfs/objects/"
	switch {
	case sub == "objects/batch" && r.Method == http.MethodPost:
		var in struct {
			Operation string      `json:"operation"`
			Objects   []lfsObject `json:"objects"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 10<<20)).Decode(&in); err != nil {
			lfsFail(w, http.StatusUnprocessableEntity, "the request is not valid JSON")
			return
		}
		if in.Operation == "upload" && !canWrite {
			lfsFail(w, http.StatusForbidden, "This token or role may not push; use a token with the scope \"write\".")
			return
		}
		// The client sends the same credentials to the object URLs.
		header := map[string]string{}
		if auth := r.Header.Get("Authorization"); auth != "" {
			header["Authorization"] = auth
		}
		out := make([]lfsObject, 0, len(in.Objects))
		for _, o := range in.Objects {
			res := lfsObject{OID: o.OID, Size: o.Size}
			exists := media.ValidOID(o.OID) && s.Core.Media.Exists(r.Context(), ws.ID, o.OID)
			switch {
			case !media.ValidOID(o.OID) || o.Size < 0:
				res.Error = &lfsError{Code: 422, Message: "not a valid object id and size"}
			case in.Operation == "download" && !exists:
				res.Error = &lfsError{Code: 404, Message: "this object has not been uploaded"}
			case in.Operation == "download":
				res.Actions = map[string]*lfsAction{"download": {Href: base + o.OID, Header: header}}
			case in.Operation == "upload" && o.Size > core.MaxUpload:
				res.Error = &lfsError{Code: 422, Message: "larger than the server accepts"}
			case in.Operation == "upload" && !exists:
				res.Actions = map[string]*lfsAction{"upload": {Href: base + o.OID, Header: header}}
			}
			out = append(out, res)
		}
		w.Header().Set("Content-Type", lfsType)
		json.NewEncoder(w).Encode(map[string]any{"transfer": "basic", "objects": out})

	case strings.HasPrefix(sub, "objects/") && r.Method == http.MethodGet:
		obj, err := s.Core.Media.Open(r.Context(), ws.ID, strings.TrimPrefix(sub, "objects/"))
		if err != nil {
			lfsFail(w, http.StatusNotFound, "no such object")
			return
		}
		defer obj.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, "", time.Time{}, obj)

	case strings.HasPrefix(sub, "objects/") && r.Method == http.MethodPut:
		if !canWrite {
			lfsFail(w, http.StatusForbidden, "This token or role may not push.")
			return
		}
		oid := strings.TrimPrefix(sub, "objects/")
		size, err := strconv.ParseInt(r.Header.Get("Content-Length"), 10, 64)
		if err != nil || size < 0 || size > core.MaxUpload {
			lfsFail(w, http.StatusBadRequest, "a Content-Length within the limit is required")
			return
		}
		if err := s.Core.Media.Put(r.Context(), ws.ID, oid, size, http.MaxBytesReader(w, r.Body, size)); err != nil {
			lfsFail(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		w.WriteHeader(http.StatusOK)

	default:
		lfsFail(w, http.StatusNotFound, "not part of the Git LFS API")
	}
}
