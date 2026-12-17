package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"see-also/internal/core"
)

// The live document: several people editing one page at once.
//
// The browsers hold the document as a Yjs document (a CRDT): every edit is an
// update that can be applied in any order, and all copies come out the same.
// The server does not read the updates. It keeps, for each page being
// edited, the updates seen so far, hands them to whoever joins, and passes
// each new one to everyone else. The text of the page is still stored as a
// draft by the browsers themselves, so nothing here needs to survive a
// restart, or even the last person leaving: the room ends with them, and the
// next person to open the page starts the document again from the draft. (A
// browser that lost its connection still holds the document, and gives it
// back to the room when it returns.)
//
// Messages are binary frames whose first byte says what they are, or JSON
// text frames for the few things said in words.
//
// The protocol, in order of a session:
//
//	server → hello {init, leader}   init: nobody has put the document in yet;
//	                                 you load it from the text. leader: you are
//	                                 the one who folds outside changes in.
//	server → update (binary 0)…      what the room knows so far
//	server → synced                  (once the room holds a document)
//	client → update (binary 0)       an edit; sent on to the others and kept
//	client → awareness (binary 1)    cursors and names; sent on, not kept
//	server → compact                 the log is long: send the whole document
//	client → snapshot (binary 2)     the whole document, replacing the log
//	server → init                    the person loading left before any update
//	                                 came: you load it instead
//	server → leader                  you are the leader now
//	client → reset                   I am taking the page alone (source editor,
//	                                 clashes): forget the document, send the
//	                                 others away
//	server → locked {editor}         then close 4423: someone holds the page alone
//	server → gone {actor}            then close 4410: the draft was discarded

const (
	frameUpdate    = 0
	frameAwareness = 1
	frameSnapshot  = 2

	closeLocked = 4423
	closeGone   = 4410

	compactAfter = 400 // updates kept before asking for a snapshot

	closeNoAccess = 4403
	closeTooBig   = 4413

	// Limits, so that one connection cannot make the server hold unbounded
	// memory: a snapshot is the whole document, an update one edit.
	maxSnapshot    = 32 << 20
	maxUpdate      = 4 << 20
	maxAwareness   = 64 << 10
	maxRoomBytes   = 96 << 20 // what a room keeps between snapshots
	compactTimeout = 20 * time.Second
)

type collabClient struct {
	conn    *websocket.Conn
	userID  string
	name    string
	minRole string // what it takes to stay in the room: editor for a page, viewer for a note
	send    chan []byte
	cancel  context.CancelFunc
}

type room struct {
	key         string
	wsID        string
	path        string
	log         [][]byte        // updates since the room began, or since the last snapshot
	initialised bool            // an update has arrived: there is a document
	clients     []*collabClient // in order of arrival; the first is the leader
	waiting     []*collabClient // joined before the document existed; told when it does
	initBy      *collabClient   // the one loading the document, until an update comes
	compacting  bool
	compactFrom int // index in log of the first update after the compact request
	compactBy   *collabClient
	compactAt   time.Time
	bytes       int // size of log
}

// askCompact asks someone in the room for the whole document, preferring
// someone other than `not` (who was asked before and did not answer).
func (rm *room) askCompact(not *collabClient) {
	by := rm.clients[0]
	for _, c := range rm.clients {
		if c != not {
			by = c
			break
		}
	}
	rm.compacting, rm.compactFrom, rm.compactBy, rm.compactAt = true, len(rm.log), by, time.Now()
	by.push(textFrame(map[string]any{"type": "compact"}))
}

type collabHub struct {
	mu    sync.Mutex
	rooms map[string]*room
}

func newCollabHub() *collabHub { return &collabHub{rooms: map[string]*room{}} }

func roomKey(wsID, path string) string { return wsID + "\x00" + path }

func textFrame(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func binaryFrame(kind byte, payload []byte) []byte {
	out := make([]byte, 1+len(payload))
	out[0] = kind
	copy(out[1:], payload)
	return out
}

func (c *collabClient) push(data []byte) {
	select {
	case c.send <- data:
	default:
		// A client that cannot keep up would miss an update and diverge: drop it instead.
		c.cancel()
	}
}

// onEvent closes the room of a draft that was discarded.
func (h *collabHub) onEvent(e core.Event) {
	if !e.Gone || e.Path == "" || (e.Type != "draft" && e.Type != "scratch") {
		return
	}
	key := roomKey(e.WorkspaceID, e.Path)
	if e.Type == "scratch" {
		key = roomKey(e.WorkspaceID, scratchRoom(e.Path))
	}
	h.mu.Lock()
	r := h.rooms[key]
	if r == nil {
		h.mu.Unlock()
		return
	}
	clients := r.clients
	delete(h.rooms, r.key)
	h.mu.Unlock()
	for _, c := range clients {
		c.push(textFrame(map[string]any{"type": "gone", "actor": e.Actor, "actor_id": e.ActorID}))
		closeSoon(c, closeGone, "the draft was discarded")
	}
}

// closeSoon closes the connection after what was queued has gone out.
func closeSoon(c *collabClient, code websocket.StatusCode, reason string) {
	go func() {
		time.Sleep(200 * time.Millisecond)
		c.conn.Close(code, reason)
		c.cancel()
	}()
}

// names lists who is in a room now, each once.
func (h *collabHub) names(key string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	rm := h.rooms[key]
	if rm == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, c := range append(append([]*collabClient{}, rm.clients...), rm.waiting...) {
		if !seen[c.userID] {
			seen[c.userID] = true
			out = append(out, c.name)
		}
	}
	return out
}

// scratchRoom is the room of a Scratchpad note; it cannot clash with a page's path.
func scratchRoom(id string) string { return "\x00scratch/" + id }

func (s *Server) handleCollab(w http.ResponseWriter, r *http.Request, rq request) {
	path, err := core.CleanPath(r.PathValue("path"))
	if err != nil {
		fail(w, err)
		return
	}
	s.serveRoom(w, r, rq, path, "editor", func(ctx context.Context) *core.Editor { return s.Core.HeldByAnother(ctx, rq.WS.ID, path, rq.User.ID) })
}

// handleScratchCollab is the live document of a Scratchpad note. Anyone who can open the workspace may write in it.
func (s *Server) handleScratchCollab(w http.ResponseWriter, r *http.Request, rq request) {
	if !writes(w, r) {
		return
	}
	n, err := s.Core.ScratchNote(r.Context(), rq.WS, r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	if n.MovedAt != nil {
		writeError(w, http.StatusConflict, "moved", "this note was moved to the pages")
		return
	}
	s.serveRoom(w, r, rq, scratchRoom(n.ID), "viewer", func(context.Context) *core.Editor { return nil })
}

// serveRoom joins the connection to the room of `name` (a page's path, or a
// note's room), unless heldBy names someone holding it alone.
func (s *Server) serveRoom(w http.ResponseWriter, r *http.Request, rq request, name, minRole string, heldBy func(context.Context) *core.Editor) {
	path := name
	conn, err := websocket.Accept(w, r, s.acceptOptions())
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(maxSnapshot + 1)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	c := &collabClient{conn: conn, userID: rq.User.ID, name: rq.User.Name, minRole: minRole, send: make(chan []byte, 256), cancel: cancel}

	go func() { // writer
		for {
			select {
			case <-ctx.Done():
				return
			case data := <-c.send:
				kind := websocket.MessageText
				if len(data) > 0 && data[0] != '{' {
					kind = websocket.MessageBinary
				}
				wctx, wcancel := context.WithTimeout(ctx, 15*time.Second)
				err := conn.Write(wctx, kind, data)
				wcancel()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()

	// Someone holding the page alone keeps everyone else out.
	if ed := heldBy(ctx); ed != nil {
		c.push(textFrame(map[string]any{"type": "locked", "editor": ed}))
		time.Sleep(200 * time.Millisecond)
		conn.Close(closeLocked, "held by "+ed.Name)
		return
	}

	h := s.collab
	h.mu.Lock()
	key := roomKey(rq.WS.ID, path)
	rm := h.rooms[key]
	if rm == nil {
		rm = &room{key: key, wsID: rq.WS.ID, path: path}
		h.rooms[key] = rm
	}
	rm.clients = append(rm.clients, c)
	init := !rm.initialised && rm.initBy == nil
	if init {
		rm.initBy = c
	}
	leader := len(rm.clients) == 1
	c.push(textFrame(map[string]any{"type": "hello", "init": init, "leader": leader, "others": len(rm.clients) - 1}))
	if rm.initialised {
		for _, u := range rm.log {
			c.push(binaryFrame(frameUpdate, u))
		}
		c.push(textFrame(map[string]any{"type": "synced"}))
	} else if !init {
		rm.waiting = append(rm.waiting, c)
	}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		r := h.rooms[key]
		if r != rm {
			return // the room was ended (a reset, a discard) and maybe begun again by others
		}
		wasLeader := len(r.clients) > 0 && r.clients[0] == c
		r.clients = without(r.clients, c)
		r.waiting = without(r.waiting, c)
		if len(r.clients) == 0 {
			delete(h.rooms, key) // the room ends with its last person
			return
		}
		if wasLeader {
			r.clients[0].push(textFrame(map[string]any{"type": "leader"}))
		}
		if r.initBy == c && !r.initialised {
			// The one loading the document left before it arrived: the next one loads it.
			r.initBy = r.clients[0]
			r.waiting = without(r.waiting, r.initBy)
			r.initBy.push(textFrame(map[string]any{"type": "init"}))
		}
	}()

	for { // reader
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if kind == websocket.MessageText {
			var msg struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(data, &msg) == nil && msg.Type == "reset" {
				s.collabReset(rm, c)
			}
			continue
		}
		if len(data) < 1 {
			continue
		}
		payload := data[1:]
		if (data[0] == frameUpdate && len(payload) > maxUpdate) || (data[0] == frameAwareness && len(payload) > maxAwareness) {
			conn.Close(closeTooBig, "message too large")
			return
		}
		h.mu.Lock()
		if rm.compacting && time.Since(rm.compactAt) > compactTimeout && len(rm.clients) > 0 {
			rm.askCompact(rm.compactBy) // the one asked did not answer: ask someone else
		}
		switch data[0] {
		case frameUpdate:
			if rm.bytes+len(payload) > maxRoomBytes {
				h.mu.Unlock()
				conn.Close(closeTooBig, "the live document is too large")
				return
			}
			rm.log = append(rm.log, payload)
			rm.bytes += len(payload)
			if !rm.initialised {
				rm.initialised = true
				rm.initBy = nil
				for _, w := range rm.waiting {
					w.push(binaryFrame(frameUpdate, payload))
					w.push(textFrame(map[string]any{"type": "synced"}))
				}
				rm.waiting = nil
			} else {
				for _, other := range rm.clients {
					if other != c {
						other.push(binaryFrame(frameUpdate, payload))
					}
				}
			}
			if (len(rm.log) > compactAfter || rm.bytes > maxRoomBytes/2) && !rm.compacting {
				rm.askCompact(nil)
			}
		case frameSnapshot:
			if rm.compacting && rm.compactBy == c {
				// The snapshot holds everything up to the request; later updates may or may not be in it, so they are kept.
				rest := rm.log[rm.compactFrom:]
				rm.log = append([][]byte{payload}, rest...)
				rm.bytes = 0
				for _, u := range rm.log {
					rm.bytes += len(u)
				}
				rm.compacting, rm.compactBy = false, nil
			}
		case frameAwareness:
			for _, other := range rm.clients {
				if other != c {
					other.push(binaryFrame(frameAwareness, payload))
				}
			}
		}
		h.mu.Unlock()
	}
}

// collabReset forgets the room's document because `by` is taking the page
// alone. The others are sent away; `by` closes its own connection after.
func (s *Server) collabReset(rm *room, by *collabClient) {
	h := s.collab
	h.mu.Lock()
	others := []*collabClient{}
	for _, c := range rm.clients {
		if c != by {
			others = append(others, c)
		}
	}
	delete(h.rooms, rm.key)
	h.mu.Unlock()
	for _, c := range others {
		c.push(textFrame(map[string]any{"type": "locked", "editor": core.Editor{ID: by.userID, Name: by.name}}))
		closeSoon(c, closeLocked, "held by "+by.name)
	}
}

func without(list []*collabClient, c *collabClient) []*collabClient {
	out := list[:0:0]
	for _, x := range list {
		if x != c {
			out = append(out, x)
		}
	}
	return out
}

// closeWithoutAccess ends the live documents of people who may no longer be
// in them: their role in the workspace changed, or their account was deactivated.
func (s *Server) closeWithoutAccess(ctx context.Context, wsID string) {
	type entry struct {
		c    *collabClient
		wsID string
	}
	var all []entry
	s.collab.mu.Lock()
	for _, rm := range s.collab.rooms {
		if wsID == "" || rm.wsID == wsID {
			for _, c := range rm.clients {
				all = append(all, entry{c, rm.wsID})
			}
		}
	}
	s.collab.mu.Unlock()
	for _, e := range all {
		role := ""
		if u, err := s.Store.UserByID(ctx, e.c.userID); err == nil && !s.Store.UserDisabled(ctx, e.c.userID) {
			if ws, err := s.Store.WorkspaceByID(ctx, e.wsID); err == nil {
				role, _ = s.Store.Role(ctx, u, ws)
			}
		}
		if roleRank[role] < roleRank[e.c.minRole] {
			e.c.conn.Close(closeNoAccess, "no access")
			e.c.cancel()
		}
	}
}
