package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"see-also/internal/core"
)

// The live channel tells everyone in a workspace who is looking at what, who
// is editing, and when a new version or draft appears. Co-editing will later
// carry the edits themselves over the same connection.

type client struct {
	conn    *websocket.Conn
	wsID    string
	userID  string
	name    string
	role    string // kept current when roles change
	path    string
	editing bool
	send    chan []byte
}

type hub struct {
	mu      sync.Mutex
	clients map[*client]bool
}

func newHub() *hub { return &hub{clients: map[*client]bool{}} }

type presence struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Editing bool   `json:"editing"`
}

func (h *hub) broadcast(wsID string, msg any) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if c.wsID == wsID {
			select {
			case c.send <- data:
			default: // a client that cannot keep up misses this message
			}
		}
	}
}

func (h *hub) presence(wsID string) []presence {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []presence{}
	for c := range h.clients {
		if c.wsID == wsID {
			out = append(out, presence{ID: c.userID, Name: c.name, Path: c.path, Editing: c.editing})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name+out[i].Path < out[j].Name+out[j].Path })
	return out
}

func (h *hub) broadcastPresence(wsID string) {
	h.broadcast(wsID, map[string]any{"type": "presence", "users": h.presence(wsID)})
}

func (h *hub) onEvent(e core.Event) { h.broadcast(e.WorkspaceID, e) }

// userConnections counts the user's open connections in a workspace.
func (h *hub) userConnections(wsID, userID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for c := range h.clients {
		if c.wsID == wsID && c.userID == userID {
			n++
		}
	}
	return n
}

// acceptOptions lets the web app's own origins open a WebSocket.
func (s *Server) acceptOptions() *websocket.AcceptOptions {
	opts := &websocket.AcceptOptions{}
	for _, origin := range append([]string{s.Cfg.PublicURL}, s.Cfg.AllowedOrigins...) {
		if u, err := url.Parse(origin); err == nil && u.Host != "" {
			opts.OriginPatterns = append(opts.OriginPatterns, u.Host)
		}
	}
	return opts
}

func (s *Server) handleLive(w http.ResponseWriter, r *http.Request, rq request) {
	conn, err := websocket.Accept(w, r, s.acceptOptions())
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(64 << 10)

	c := &client{conn: conn, wsID: rq.WS.ID, userID: rq.User.ID, name: rq.User.Name, role: rq.Role, send: make(chan []byte, 64)}
	s.hub.mu.Lock()
	s.hub.clients[c] = true
	s.hub.mu.Unlock()
	s.hub.broadcastPresence(c.wsID)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer func() {
		s.hub.mu.Lock()
		delete(s.hub.clients, c)
		s.hub.mu.Unlock()
		if s.hub.userConnections(c.wsID, c.userID) == 0 {
			// Their last tab is gone: free the documents they were editing.
			s.Core.ReleaseDrafts(context.Background(), c.wsID, c.userID)
		}
		s.hub.broadcastPresence(c.wsID)
	}()

	go func() { // writer
		for {
			select {
			case <-ctx.Done():
				return
			case data := <-c.send:
				wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Write(wctx, websocket.MessageText, data)
				wcancel()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()

	for { // reader: the client reports where it is, and repeats it as a heartbeat
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var msg struct {
			Type    string `json:"type"`
			Path    string `json:"path"`
			Editing bool   `json:"editing"`
		}
		if json.Unmarshal(data, &msg) != nil || msg.Type != "presence" {
			continue
		}
		s.hub.mu.Lock()
		changed := c.path != msg.Path || c.editing != msg.Editing
		c.path, c.editing = msg.Path, msg.Editing
		role := c.role
		s.hub.mu.Unlock()
		if msg.Editing && msg.Path != "" && !strings.HasPrefix(msg.Path, "~") && roleRank[role] >= roleRank["editor"] {
			s.Core.TouchDraft(ctx, c.wsID, msg.Path, c.userID)
		}
		if changed {
			s.hub.broadcastPresence(c.wsID)
		}
	}
}
