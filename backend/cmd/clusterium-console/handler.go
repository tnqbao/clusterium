package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

const cookieName = "__Host-clusterium-control"

type console struct {
	web        *browserGate
	origin     *url.URL
	access     *accessVerifier
	login      string
	namespaces []string
	src        podsSource
	ui         http.Handler
	step       stepUp
	now        func() time.Time
	requests   chan struct{}
	scoped     *scopedOps
	capture    *captureSwitch
}

func problem(w http.ResponseWriter, message string, code int) { http.Error(w, message, code) }

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func securityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
}

func (c *console) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	securityHeaders(w)
	if r.Host != c.origin.Host {
		problem(w, "Forbidden", 403)
		return
	}
	// Bound the browser login/enrollment queue as well as API and JWKS work.
	if c.requests != nil {
		select {
		case c.requests <- struct{}{}:
			defer func() { <-c.requests }()
		default:
			problem(w, "Console busy", 429)
			return
		}
	}
	if c.web != nil {
		c.browserHandler(w, r)
		return
	}
	c.servePrivate(w, r)
}

// The socket transports expose only authenticated APIs. The optional browser
// gateway owns the workspace and strips /ops from its authenticated requests.
func (c *console) servePrivate(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" || !c.authorized(r) {
		problem(w, "Forbidden", 403)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/private-console/") {
		problem(w, "Not found", 404)
		return
	}
	if r.Header.Get("X-Clusterium-Console") != "1" {
		problem(w, "Forbidden", 403)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != c.origin.String() {
		problem(w, "Forbidden", 403)
		return
	}
	var account *accessSession
	if c.web != nil {
		account = c.web.admin.namedSession(r, c.now())
	}
	if c.namedAPI(w, r, account) {
		return
	}
	if account != nil && !account.owner {
		c.serveAccess(w, r, account)
		return
	}
	if c.web != nil && len(r.CookiesNamed(adminCookie)) > 0 {
		if s := c.web.admin.accessSession(r, c.now()); s != nil {
			c.serveAccess(w, r, s)
			return
		}
		scoped, release, ok := c.web.admin.bind(r, c.now())
		if !ok {
			problem(w, "Admin session expired", 401)
			return
		}
		defer release()
		r = scoped
	}
	switch r.URL.Path {
	case scopePath + "keys":
		c.accessKeys(w, r)
	case "/private-console/v1/session":
		if r.Method != http.MethodGet {
			problem(w, "Method not allowed", 405)
			return
		}
		v := map[string]any{"login": c.login, "namespaces": c.namespaces, "controlAvailable": c.origin.Scheme == "https" && c.step.configured()}
		// This response is available only after server-side authentication.
		// Public shells never contain actionable log controls.
		v["logControls"] = logControls()
		if c.web != nil {
			if until := c.web.admin.active(r, c.now(), false); !until.IsZero() {
				v["login"], v["admin"], v["controlAvailable"] = "admin", true, false
				v["keyManagement"] = c.web.admin.managesKeys()
				if account != nil {
					v["accountId"], v["username"], v["accountManagement"] = account.accountID, account.username, true
				}
				c.web.admin.mu.Lock()
				v["userManagement"] = c.web.admin.named != nil
				c.web.admin.mu.Unlock()
				v["viewExpiresAt"] = until.UTC().Format(time.RFC3339Nano)
				reply(w, v)
				return
			}
			if cookie, err := r.Cookie(viewCookie); err == nil {
				until := c.web.view.active(c.now(), cookie.Value, false)
				if !until.IsZero() {
					v["viewExpiresAt"] = until.UTC().Format(time.RFC3339Nano)
				}
			}
		}
		name, _ := c.controlCookie()
		if token, err := r.Cookie(name); err == nil && c.origin.Scheme == "https" {
			if until := c.step.active(c.now(), token.Value, false); !until.IsZero() {
				v["controlExpiresAt"] = until.UTC().Format(time.RFC3339)
			}
		}
		reply(w, v)
	case "/private-console/v1/traffic-capture":
		c.trafficCapture(w, r)
	case "/private-console/v1/control":
		c.control(w, r)
	case scopePath + "settings-export":
		c.exportSettings(w, r)
	default:
		if c.scoped != nil && c.scoped.serve(w, r, c, adminCookie) {
			return
		}
		c.inventory(w, r)
	}
}

func logControls() []string {
	return []string{"dock", "inspector", "load", "quick"}
}

type loginInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func readLogin(w http.ResponseWriter, r *http.Request) (loginInput, bool) {
	var input loginInput
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	d.DisallowUnknownFields()
	if err := d.Decode(&input); err != nil || !usernamePattern.MatchString(input.Username) || len(input.Password) < 1 || len(input.Password) > 128 {
		problem(w, "Enter a valid username and password", 400)
		return input, false
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		problem(w, "Invalid request", 400)
		return input, false
	}
	return input, true
}

func (c *console) control(w http.ResponseWriter, r *http.Request) {
	if c.origin.Scheme != "https" || r.Header.Get("Origin") != c.origin.String() {
		problem(w, "Control requires the private HTTPS origin", 403)
		return
	}
	name, path := c.controlCookie()
	switch r.Method {
	case http.MethodPost:
		if r.Header.Get("Content-Type") != "application/json" {
			problem(w, "Expected JSON", 415)
			return
		}
		req, ok := readLogin(w, r)
		if !ok {
			return
		}
		token, until, code := c.step.exchange(c.now(), req.Username, req.Password)
		if code != 200 {
			problem(w, "Username/password invalid, unavailable or temporarily locked", code)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: name, Value: token, Path: path, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, Expires: until, MaxAge: int(controlTTL.Seconds())})
		reply(w, map[string]any{"authenticated": true, "expiresAt": until.UTC().Format(time.RFC3339), "actions": []string{}})
	case http.MethodDelete:
		if token, err := r.Cookie(name); err == nil {
			c.step.active(c.now(), token.Value, true)
		}
		http.SetCookie(w, &http.Cookie{Name: name, Path: path, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
		w.WriteHeader(204)
	default:
		problem(w, "Method not allowed", 405)
	}
}

func (c *console) inventory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		problem(w, "Method not allowed", 405)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/private-console/v1/namespaces/"), "/")
	if !strings.HasPrefix(r.URL.Path, "/private-console/v1/namespaces/") || len(parts) < 2 || parts[1] != "pods" {
		problem(w, "Not found", 404)
		return
	}
	allowed := false
	for _, ns := range c.namespaces {
		if parts[0] == ns {
			allowed = true
			break
		}
	}
	if !allowed {
		problem(w, "Namespace not allowed", 403)
		return
	}
	if len(parts) == 2 {
		ps, err := c.src.list(r.Context(), parts[0])
		if err != nil {
			problem(w, "Pod list unavailable", 502)
			return
		}
		out := make([]podView, 0, min(maxPods, len(ps.Items)))
		for i := 0; i < min(maxPods, len(ps.Items)); i++ {
			out = append(out, viewPod(&ps.Items[i]))
		}
		reply(w, map[string]any{"items": out, "truncated": len(ps.Items) > maxPods || ps.Continue != ""})
		return
	}
	if len(parts) != 4 || parts[3] != "logs" || len(validation.IsDNS1123Subdomain(parts[2])) != 0 {
		problem(w, "Not found", 404)
		return
	}
	c.logs(w, r, parts[0], parts[2])
}

func (c *console) logs(w http.ResponseWriter, r *http.Request, ns, name string) {
	q := r.URL.Query()
	for k, v := range q {
		if len(v) != 1 || (k != "uid" && k != "container" && k != "previous") {
			problem(w, "Invalid log query", 400)
			return
		}
	}
	uid, container, previous := q.Get("uid"), q.Get("container"), q.Get("previous")
	if uid == "" || len(uid) > 64 || len(validation.IsDNS1123Label(container)) != 0 || (previous != "" && previous != "false" && previous != "true") {
		problem(w, "A Pod UID and container are required", 400)
		return
	}
	ctx := r.Context()
	p, err := c.src.get(ctx, ns, name)
	if err != nil {
		problem(w, "Pod unavailable", 404)
		return
	}
	if string(p.UID) != uid {
		problem(w, "Pod changed; refresh the list", 409)
		return
	}
	if !hasContainer(p, container) {
		problem(w, "Container does not belong to this Pod", 404)
		return
	}
	bytes, lines := int64(maxLogs+1), int64(maxLines)
	stream, err := c.src.logs(ctx, ns, name, core.PodLogOptions{Container: container, Previous: previous == "true", LimitBytes: &bytes, TailLines: &lines, Timestamps: true})
	if err != nil {
		problem(w, "Logs unavailable for the selected container", 404)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(stream, bytes))
	_ = stream.Close()
	if err != nil {
		problem(w, "Logs unavailable", 502)
		return
	}
	// Discard data if the name was rebound while logs were being retrieved.
	checked, err := c.src.get(ctx, ns, name)
	if err != nil || string(checked.UID) != uid {
		problem(w, "Pod changed; refresh the list", 409)
		return
	}
	if len(raw) > maxLogs {
		raw = raw[:maxLogs]
		w.Header().Set("X-Clusterium-Truncated", "true")
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
	_, _ = w.Write(raw)
}
