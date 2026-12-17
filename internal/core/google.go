package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"see-also/internal/gitstore"
	"see-also/internal/store"
)

// Google Docs, linked into a workspace. A linked doc is a Markdown page whose
// front matter says `google_doc: <file id>` and whose body is a copy of the
// doc, exported by Google as Markdown. Google stays the place to edit it; the
// copy is refreshed when the doc changes, using the Google access of the
// person who linked it. Because the copy is an ordinary page, it is
// searchable, linkable, readable on GitHub, and its history is in git.

// GoogleConfig is the OAuth client the server uses, and Google's addresses
// (replaced in tests).
type GoogleConfig struct {
	ClientID, ClientSecret string
	TokenURL               string // https://oauth2.googleapis.com/token
	APIBase                string // https://www.googleapis.com
}

var (
	// ErrGoogleOff means the server has no Google OAuth client.
	ErrGoogleOff = errors.New("Google is not configured on this server (SEEALSO_GOOGLE_CLIENT_ID)")
	// ErrGoogleGrant means the person has not let the app read their Google Drive, or took it back.
	ErrGoogleGrant = errors.New("SeeAlso needs your permission to read Google Docs first")
)

// GoogleError is something Google refused, in words for the person.
type GoogleError struct{ Message string }

func (e *GoogleError) Error() string { return e.Message }

const googleDocType = "application/vnd.google-apps.document"

var googleClient = &http.Client{Timeout: 60 * time.Second}

type googleToken struct {
	value   string
	expires time.Time
}

type googleTokens struct {
	mu     sync.Mutex
	byUser map[string]googleToken
}

// SaveGoogleGrant keeps someone's permission to read their Drive.
func (c *Core) SaveGoogleGrant(ctx context.Context, user *store.User, email, refreshToken string) error {
	sealed, err := c.encrypt(refreshToken)
	if err != nil {
		return err
	}
	c.forgetGoogleToken(user.ID)
	return c.Store.PutGoogleGrant(ctx, store.GoogleGrant{UserID: user.ID, Email: email, RefreshToken: sealed})
}

// HasGoogleGrant reports whether the person has let the app read their Drive.
func (c *Core) HasGoogleGrant(ctx context.Context, user *store.User) bool {
	_, err := c.Store.GoogleGrant(ctx, user.ID)
	return err == nil
}

func (c *Core) forgetGoogleToken(userID string) {
	c.gtokens.mu.Lock()
	delete(c.gtokens.byUser, userID)
	c.gtokens.mu.Unlock()
}

// accessToken returns a current access token for the user's Drive, renewing
// it from the stored refresh token when it has run out.
func (c *Core) accessToken(ctx context.Context, userID string) (string, error) {
	c.gtokens.mu.Lock()
	if t, ok := c.gtokens.byUser[userID]; ok && time.Now().Before(t.expires) {
		c.gtokens.mu.Unlock()
		return t.value, nil
	}
	c.gtokens.mu.Unlock()

	grant, err := c.Store.GoogleGrant(ctx, userID)
	if err == store.ErrNotFound {
		return "", ErrGoogleGrant
	}
	if err != nil {
		return "", err
	}
	refresh, err := c.decrypt(grant.RefreshToken)
	if err != nil {
		return "", err
	}
	form := url.Values{"client_id": {c.Google.ClientID}, "client_secret": {c.Google.ClientSecret},
		"refresh_token": {refresh}, "grant_type": {"refresh_token"}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.Google.TokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := googleClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("Google did not answer: %w", err)
	}
	defer res.Body.Close()
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
	}
	json.NewDecoder(res.Body).Decode(&out)
	if out.Error == "invalid_grant" {
		// Taken back in the Google account, or expired: ask again next time.
		c.Store.DeleteGoogleGrant(ctx, userID)
		return "", ErrGoogleGrant
	}
	if res.StatusCode != http.StatusOK || out.AccessToken == "" {
		return "", fmt.Errorf("Google refused to renew access (%s %s)", res.Status, out.Error)
	}
	c.gtokens.mu.Lock()
	c.gtokens.byUser[userID] = googleToken{value: out.AccessToken, expires: time.Now().Add(time.Duration(out.ExpiresIn-60) * time.Second)}
	c.gtokens.mu.Unlock()
	return out.AccessToken, nil
}

// drive calls the Drive API as the user. A token Google no longer accepts is
// renewed once.
func (c *Core) drive(ctx context.Context, userID, p string, query url.Values) ([]byte, error) {
	query.Set("supportsAllDrives", "true")
	for attempt := 0; ; attempt++ {
		token, err := c.accessToken(ctx, userID)
		if err != nil {
			return nil, err
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.Google.APIBase+p+"?"+query.Encode(), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := googleClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("Google did not answer: %w", err)
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 12<<20))
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		switch {
		case res.StatusCode == http.StatusOK:
			return body, nil
		case res.StatusCode == http.StatusUnauthorized && attempt == 0:
			c.forgetGoogleToken(userID)
			continue
		case res.StatusCode == http.StatusNotFound:
			return nil, &GoogleError{"Google says this document does not exist, or the person who linked it cannot open it."}
		}
		var gerr struct {
			Error struct{ Message string } `json:"error"`
		}
		json.Unmarshal(body, &gerr)
		if gerr.Error.Message == "" {
			gerr.Error.Message = res.Status
		}
		return nil, &GoogleError{"Google refused: " + gerr.Error.Message}
	}
}

type driveFile struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	MimeType     string `json:"mimeType"`
	ModifiedTime string `json:"modifiedTime"`
	WebViewLink  string `json:"webViewLink"`
}

func (c *Core) driveFile(ctx context.Context, userID, id string) (*driveFile, error) {
	body, err := c.drive(ctx, userID, "/drive/v3/files/"+url.PathEscape(id), url.Values{"fields": {"id,name,mimeType,modifiedTime,webViewLink"}})
	if err != nil {
		return nil, err
	}
	f := &driveFile{}
	if err := json.Unmarshal(body, f); err != nil {
		return nil, err
	}
	return f, nil
}

func (c *Core) driveMarkdown(ctx context.Context, userID, id string) (string, error) {
	body, err := c.drive(ctx, userID, "/drive/v3/files/"+url.PathEscape(id)+"/export", url.Values{"mimeType": {"text/markdown"}})
	return string(body), err
}

var googleIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{20,}$`)
var googleURLRe = regexp.MustCompile(`/d/([A-Za-z0-9_-]{20,})`)

// GoogleDocID finds the file id in a Google Docs address, or takes a bare id.
func GoogleDocID(ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	if googleIDRe.MatchString(ref) {
		return ref, true
	}
	if u, err := url.Parse(ref); err == nil && strings.HasSuffix(u.Host, "google.com") {
		if m := googleURLRe.FindStringSubmatch(u.Path); m != nil {
			return m[1], true
		}
		if id := u.Query().Get("id"); googleIDRe.MatchString(id) {
			return id, true
		}
	}
	return "", false
}

// LinkGoogleDoc copies a Google Doc into folder as a new page and keeps it
// up to date from then on.
func (c *Core) LinkGoogleDoc(ctx context.Context, ws *store.Workspace, user *store.User, folder, ref string) (string, error) {
	if c.Google == nil {
		return "", ErrGoogleOff
	}
	id, ok := GoogleDocID(ref)
	if !ok {
		return "", invalid("that is not the address of a Google Doc")
	}
	if existing := c.Store.PathOfGoogleDoc(ctx, ws.ID, id); existing != "" {
		return "", invalid("this Google Doc is already linked, as %s", existing)
	}
	file, err := c.driveFile(ctx, user.ID, id)
	if err != nil {
		return "", err
	}
	if file.MimeType != googleDocType {
		return "", invalid("only Google Docs can be linked for now; this is a %s", strings.TrimPrefix(file.MimeType, "application/vnd.google-apps."))
	}
	md, err := c.driveMarkdown(ctx, user.ID, id)
	if err != nil {
		return "", err
	}

	repo, head, err := c.resolve(ws, "")
	if err != nil {
		return "", err
	}
	entries, err := repo.Tree(head)
	if err != nil {
		return "", err
	}
	taken := map[string]bool{}
	for _, e := range entries {
		taken[strings.ToLower(e.Path)] = true
		if d := path.Dir(e.Path); d != "." {
			taken[strings.ToLower(d)] = true
		}
	}
	base := slugify(file.Name)
	target := path.Join(strings.Trim(folder, "/"), base+".md")
	for n := 2; taken[strings.ToLower(target)] || taken[strings.ToLower(strings.TrimSuffix(target, ".md")+"-images")]; n++ {
		target = path.Join(strings.Trim(folder, "/"), fmt.Sprintf("%s-%d.md", base, n))
	}
	if _, err := CleanPath(target); err != nil {
		return "", err
	}
	changes := googleCopy(target, file, md, entries)
	if _, err := c.Save(ctx, ws, Actor{User: user, Via: "google"}, SaveRequest{Base: head,
		Message: fmt.Sprintf("Link the Google Doc “%s”", file.Name), Changes: changes}); err != nil {
		return "", err
	}
	return target, c.Store.PutGoogleLink(ctx, ws.ID, id, user.ID, file.ModifiedTime)
}

// TakeOverGoogleDoc makes user's Google access the one that refreshes the
// doc copied at p, for when the person who linked it has left or lost access.
func (c *Core) TakeOverGoogleDoc(ctx context.Context, ws *store.Workspace, user *store.User, p string) error {
	if c.Google == nil {
		return ErrGoogleOff
	}
	if !c.HasGoogleGrant(ctx, user) {
		return ErrGoogleGrant
	}
	doc, err := c.Store.GetDoc(ctx, ws.ID, p)
	if err != nil || doc.GoogleDoc == "" {
		return invalid("%s is not a copy of a Google Doc", p)
	}
	return c.Store.SetGoogleLinker(ctx, ws.ID, doc.GoogleDoc, user.ID)
}

// RefreshGoogleDoc takes a new copy of a linked doc if it changed in Google
// (or always, with force). It reports whether the page changed.
func (c *Core) RefreshGoogleDoc(ctx context.Context, ws *store.Workspace, fileID string, force bool) (bool, error) {
	if c.Google == nil {
		return false, ErrGoogleOff
	}
	link, err := c.Store.GoogleLink(ctx, ws.ID, fileID)
	if err != nil {
		return false, err
	}
	if link.Path == "" {
		return false, nil // the page was deleted; nothing to refresh
	}
	record := func(modified string, err error) (bool, error) {
		msg := ""
		switch {
		case errors.Is(err, ErrGoogleGrant):
			msg = link.LinkedByName + "’s Google access is no longer valid, so this copy is not being refreshed. Link the doc again to refresh it with your access."
		case err != nil:
			msg = err.Error()
		}
		c.Store.GoogleChecked(ctx, ws.ID, fileID, modified, msg)
		return false, err
	}
	file, err := c.driveFile(ctx, link.LinkedBy, fileID)
	if err != nil {
		return record("", err)
	}
	if file.ModifiedTime == link.ModifiedTime && !force {
		return record("", nil)
	}
	md, err := c.driveMarkdown(ctx, link.LinkedBy, fileID)
	if err != nil {
		return record("", err)
	}
	user, err := c.Store.UserByID(ctx, link.LinkedBy)
	if err != nil {
		return record("", err)
	}
	repo, head, err := c.resolve(ws, "")
	if err != nil {
		return record("", err)
	}
	entries, err := repo.Tree(head)
	if err != nil {
		return record("", err)
	}
	commit, err := c.Save(ctx, ws, Actor{User: user, Via: "google"}, SaveRequest{Base: head, KeepDrafts: true, SkipReview: true,
		Message: fmt.Sprintf("Update %s from Google Docs", link.Path), Changes: googleCopy(link.Path, file, md, entries)})
	if err != nil {
		return record("", err)
	}
	record(file.ModifiedTime, nil)
	return commit != head, nil
}

// RefreshGoogleDocs checks every linked doc once. Run it now and then.
func (c *Core) RefreshGoogleDocs(ctx context.Context) {
	if c.Google == nil {
		return
	}
	links, err := c.Store.GoogleLinks(ctx)
	if err != nil {
		slog.Error("listing Google Docs", "error", err)
		return
	}
	for _, l := range links {
		if l.Path == "" {
			continue
		}
		ws, err := c.Store.WorkspaceByID(ctx, l.WorkspaceID)
		if err != nil {
			continue
		}
		if _, err := c.RefreshGoogleDoc(ctx, ws, l.FileID, false); err != nil {
			slog.Warn("refreshing a Google Doc", "workspace", ws.Slug, "path", l.Path, "error", err)
		}
	}
}

// ---- the copy ----------------------------------------------------------------------

// Pictures in Google's Markdown export: reference definitions with the
// picture inline, `[image1]: <data:image/png;base64,...>`.
var dataImageRe = regexp.MustCompile(`(?m)^\[([^\]\n]+)\]:\s*<?data:image/(png|jpeg|jpg|gif|webp|svg\+xml);base64,([A-Za-z0-9+/=\s]+?)>?\s*$`)

// googleCopy is the set of changes that makes the page at p (and its
// pictures folder) the copy of the doc: the page, the pictures, and the
// removal of pictures the doc no longer has.
func googleCopy(p string, file *driveFile, md string, entries []gitstore.Entry) []Change {
	stem := strings.TrimSuffix(path.Base(p), path.Ext(p))
	imagesDir := path.Join(path.Dir(p), stem+"-images")
	var changes []Change
	kept := map[string]bool{}
	md = dataImageRe.ReplaceAllStringFunc(md, func(def string) string {
		m := dataImageRe.FindStringSubmatch(def)
		data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(m[3]), ""))
		if err != nil {
			return def
		}
		ext := map[string]string{"jpeg": "jpg", "svg+xml": "svg"}[m[2]]
		if ext == "" {
			ext = m[2]
		}
		name := SafeFileName(m[1]) + "." + ext
		target := path.Join(imagesDir, name)
		encoded := base64.StdEncoding.EncodeToString(data)
		changes = append(changes, Change{Path: target, ContentBase64: &encoded})
		kept[target] = true
		return fmt.Sprintf("[%s]: %s-images/%s", m[1], encodeLink(stem), name)
	})
	for _, e := range entries {
		if strings.HasPrefix(e.Path, imagesDir+"/") && !kept[e.Path] {
			changes = append(changes, Change{Path: e.Path, Delete: true})
		}
	}
	title, _ := json.Marshal(file.Name)
	link := file.WebViewLink
	if link == "" {
		link = "https://docs.google.com/document/d/" + file.ID + "/edit"
	}
	page := fmt.Sprintf("---\n# A copy of a Google Doc, refreshed when the doc changes. Edit it in Google Docs:\n# changes made to this file are replaced by the next copy.\ntitle: %s\ngoogle_doc: %s\nsource: %s\n---\n\n%s",
		title, file.ID, link, strings.TrimLeft(strings.ReplaceAll(md, "\r\n", "\n"), "\n"))
	if !strings.HasSuffix(page, "\n") {
		page += "\n"
	}
	return append([]Change{{Path: p, Content: &page}}, changes...)
}

// slugify makes a file name from a title: "Q3 Plan (draft)" → "q3-plan-draft".
func slugify(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127 && r != ' ' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.TrimRight(b.String(), "-")
	if s == "" {
		return "google-doc"
	}
	if r := []rune(s); len(r) > 80 {
		s = strings.TrimRight(string(r[:80]), "-")
	}
	return s
}
