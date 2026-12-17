package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"see-also/internal/core"
	"see-also/internal/markdown"
	"see-also/internal/media"
)

// Pinned designs: see internal/core/designs.go.

const maxPinUpload = 200 << 20 // all of one pin's pictures together

// handleSavePin adds, updates or removes a pinned design, with pictures of its
// frames, as multipart/form-data: "path", "base_commit", "index" (-1 to add),
// "pin" (the design as JSON; leave it out to remove the pin), and a file
// "frame-N" for each frame N with a new picture.
func (s *Server) handleSavePin(w http.ResponseWriter, r *http.Request, rq request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPinUpload)
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid", "send the pin as multipart/form-data")
		return
	}
	var p, base, pinJSON string
	index := -1
	var images []core.PinImage
	defer func() {
		for _, img := range images {
			img.File.Close()
		}
	}()
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid", "the upload could not be read: "+err.Error())
			return
		}
		name := part.FormName()
		if n, ok := strings.CutPrefix(name, "frame-"); ok {
			frame, err := strconv.Atoi(n)
			if err != nil {
				continue
			}
			spooled, err := media.Spool(part, core.MaxUpload)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid", "the picture could not be read: "+err.Error())
				return
			}
			images = append(images, core.PinImage{Frame: frame, Name: part.FileName(), File: spooled})
			continue
		}
		value, _ := io.ReadAll(io.LimitReader(part, 64<<10))
		switch name {
		case "path":
			p = string(value)
		case "base_commit":
			base = string(value)
		case "index":
			if index, err = strconv.Atoi(string(value)); err != nil {
				writeError(w, http.StatusBadRequest, "invalid", "index must be a number")
				return
			}
		case "pin":
			pinJSON = string(value)
		}
	}
	var pin *markdown.DesignPin
	if pinJSON != "" {
		pin = &markdown.DesignPin{}
		if err := json.Unmarshal([]byte(pinJSON), pin); err != nil {
			writeError(w, http.StatusBadRequest, "invalid", "the pin is not valid JSON")
			return
		}
	}
	res, err := s.Core.SavePin(r.Context(), rq.WS, rq.actor(), p, index, pin, images, base)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleDesignPins: GET /design-pins?link=…, the pages that pin a design of
// the Figma file the link is to, and what the link points at.
func (s *Server) handleDesignPins(w http.ResponseWriter, r *http.Request, rq request) {
	ref, pins, err := s.Core.DesignPins(r.Context(), rq.WS, r.URL.Query().Get("link"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ref": ref, "pins": pins})
}
