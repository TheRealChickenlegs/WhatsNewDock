package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/whatsnewdock/whatsnewdock/internal/server/auth"
	"github.com/whatsnewdock/whatsnewdock/internal/store"
)

func TestRequireSession_RevokesDeletedAndDemotedLocalUsers(t *testing.T) {
	s := newAgentOnlyTestServer(t)

	hash, err := auth.HashPassword("SuperSecret!123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	u := &store.User{Username: "second_admin", Role: auth.RoleAdmin, PasswordHash: hash}
	if err := s.st.CreateUser(u); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	tok, err := s.auth.IssueSession(u.Username, auth.RoleAdmin, "local")
	if err != nil {
		t.Fatalf("IssueSession: %v", err)
	}

	callUsers := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		return rec
	}
	callMe := func(token string) map[string]any {
		req := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("/api/auth/me status = %d, want 200", rec.Code)
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode /api/auth/me: %v", err)
		}
		return out
	}

	// 1. Active local admin succeeds
	if rec := callUsers(tok); rec.Code != http.StatusOK {
		t.Fatalf("active local admin GET /api/v1/users = %d, want 200", rec.Code)
	}
	if me := callMe(tok); me["authenticated"] != true || me["role"] != auth.RoleAdmin {
		t.Fatalf("active local admin /api/auth/me = %v", me)
	}

	// 2. Demoting local admin to viewer immediately enforces 403 on admin routes and refreshes /api/auth/me role
	if err := s.st.UpdateUserRole(u.ID, auth.RoleViewer); err != nil {
		t.Fatalf("UpdateUserRole: %v", err)
	}
	if rec := callUsers(tok); rec.Code != http.StatusForbidden {
		t.Fatalf("demoted admin GET /api/v1/users = %d, want 403", rec.Code)
	}
	if me := callMe(tok); me["authenticated"] != true || me["role"] != auth.RoleViewer {
		t.Fatalf("demoted admin /api/auth/me = %v, want authenticated=true role=viewer", me)
	}

	// 3. Deleting local user immediately rejects their session with 401 and authenticated=false
	if err := s.st.DeleteUser(u.ID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	if rec := callUsers(tok); rec.Code != http.StatusUnauthorized {
		t.Fatalf("deleted user GET /api/v1/users = %d, want 401", rec.Code)
	}
	if me := callMe(tok); me["authenticated"] != false {
		t.Fatalf("deleted user /api/auth/me = %v, want authenticated=false", me)
	}

	// 4. OIDC session without local DB row remains accepted
	oidcTok, err := s.auth.IssueSession("oidc_admin@example.com", auth.RoleAdmin, "oidc")
	if err != nil {
		t.Fatalf("IssueSession(oidc): %v", err)
	}
	if rec := callUsers(oidcTok); rec.Code != http.StatusOK {
		t.Fatalf("oidc admin GET /api/v1/users = %d, want 200", rec.Code)
	}
}
