package creativestudio

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"infinite-canvas/backend/internal/loopbackhost"
)

const sessionCookie = "creative_session"

// AuthenticateRequest resolves only the server-issued creative session cookie.
// It never accepts caller-supplied account or workspace identifiers.
func (s *Store) AuthenticateRequest(r *http.Request) (*Account, error) {
	if s == nil || r == nil {
		return nil, ErrCredentials
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil, ErrCredentials
	}
	return s.Authenticate(r.Context(), cookie.Value)
}

type accountView struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	Disabled bool   `json:"disabled"`
	Credits  int64  `json:"credits"`
}

func view(a Account) accountView {
	return accountView{ID: a.ID, Username: a.Username, Role: a.Role, Disabled: a.Disabled, Credits: a.Credits}
}

// HTTPHandler is an account API building block. It does not authorize or
// isolate any other BeefTV endpoint; callers must enforce that separately.
func HTTPHandler(store *Store, origin string, allowLoopbackHTTP bool) (http.Handler, error) {
	u, err := url.Parse(origin)
	if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Host == "" {
		return nil, ErrInvalid
	}
	secure := u.Scheme == "https"
	if !secure {
		if !allowLoopbackHTTP || u.Scheme != "http" || !loopbackhost.IsLoopbackHost(u.Hostname()) {
			return nil, ErrInvalid
		}
	}
	expected := u.Scheme + "://" + u.Host
	limits := newLoginRateLimiter(defaultLoginRateLimitFailures, defaultLoginRateLimitWindow)
	mux := http.NewServeMux()
	send := func(w http.ResponseWriter, code int, body any) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(body)
	}
	fail := func(w http.ResponseWriter, code int, reason string) {
		send(w, code, map[string]string{"error": reason})
	}
	sameOrigin := func(r *http.Request) bool {
		return r.Header.Get("Origin") == expected && !strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site")
	}
	read := func(w http.ResponseWriter, r *http.Request, out any) bool {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if d.Decode(out) != nil {
			return false
		}
		var rest any
		return errors.Is(d.Decode(&rest), io.EOF)
	}
	auth := store.AuthenticateRequest
	mux.HandleFunc("POST /creative-auth/login", func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			fail(w, 403, "origin_forbidden")
			return
		}
		var input struct {
			Username string `json:"username"`
			Secret   string `json:"secret"`
		}
		if !read(w, r, &input) {
			fail(w, 400, "invalid_input")
			return
		}
		clientIP := loginClientIP(r)
		if !limits.allow(clientIP) {
			send(w, http.StatusTooManyRequests, map[string]string{"error": "rate_limited", "message": loginRateLimitMessage})
			return
		}
		token, a, e := store.login(r.Context(), input.Username, input.Secret, 12*time.Hour, clientIP)
		if e != nil {
			limits.recordFailure(clientIP)
			fail(w, 401, "invalid_credentials")
			return
		}
		limits.recordSuccess(clientIP)
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", MaxAge: 43200, HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
		send(w, 200, map[string]any{"user": view(*a)})
	})
	mux.HandleFunc("GET /creative-auth/me", func(w http.ResponseWriter, r *http.Request) {
		a, e := auth(r)
		if e != nil {
			fail(w, 401, "unauthenticated")
			return
		}
		send(w, 200, map[string]any{"user": view(*a)})
	})
	mux.HandleFunc("POST /creative-auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			fail(w, 403, "origin_forbidden")
			return
		}
		if c, e := r.Cookie(sessionCookie); e == nil {
			if store.Logout(r.Context(), c.Value) != nil {
				fail(w, 500, "logout_failed")
				return
			}
		}
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1, HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
		send(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /creative-admin/accounts", func(w http.ResponseWriter, r *http.Request) {
		a, e := auth(r)
		if e != nil {
			fail(w, 401, "unauthenticated")
			return
		}
		rows, e := store.ListAccounts(r.Context(), a.ID)
		if e != nil {
			fail(w, 403, "forbidden")
			return
		}
		out := make([]accountView, 0, len(rows))
		for _, row := range rows {
			out = append(out, view(row))
		}
		send(w, 200, map[string]any{"accounts": out})
	})
	mux.HandleFunc("POST /creative-admin/accounts", func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			fail(w, 403, "origin_forbidden")
			return
		}
		a, e := auth(r)
		if e != nil {
			fail(w, 401, "unauthenticated")
			return
		}
		var input struct {
			Username string `json:"username"`
			Secret   string `json:"secret"`
		}
		if !read(w, r, &input) {
			fail(w, 400, "invalid_input")
			return
		}
		if e = store.CreateAccount(r.Context(), a.ID, input.Username, input.Secret); e != nil {
			if errors.Is(e, ErrForbidden) {
				fail(w, 403, "forbidden")
			} else {
				fail(w, 400, "create_failed")
			}
			return
		}
		send(w, 201, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /creative-admin/credits", func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			fail(w, 403, "origin_forbidden")
			return
		}
		a, e := auth(r)
		if e != nil {
			fail(w, 401, "unauthenticated")
			return
		}
		var input struct {
			AccountID   string `json:"accountId"`
			OperationID string `json:"operationId"`
			Reason      string `json:"reason"`
			Amount      int64  `json:"amount"`
		}
		if !read(w, r, &input) {
			fail(w, 400, "invalid_input")
			return
		}
		if e = store.Grant(r.Context(), a.ID, input.AccountID, input.OperationID, input.Reason, input.Amount); e != nil {
			if errors.Is(e, ErrForbidden) {
				fail(w, 403, "forbidden")
			} else if errors.Is(e, ErrConflict) {
				fail(w, 409, "operation_conflict")
			} else {
				fail(w, 400, "grant_failed")
			}
			return
		}
		send(w, 200, map[string]bool{"ok": true})
	})
	return mux, nil
}
