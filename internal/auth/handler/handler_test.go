package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"
	"github.com/scripd-app/scripd/internal/auth/service"
)

func TestRegisterSetsSecureHttpOnlySessionCookies(t *testing.T) {
	now := time.Now().UTC()
	stub := &stubAuthService{result: service.SessionResult{
		User:             service.Profile{ID: "7f5e4d3c-2b1a-4f09-8e7d-6c5b4a392817", Username: "reader_one", Email: "reader@example.com", DisplayName: "Reader", CreatedAt: now},
		AccessToken:      "access-token-value",
		RefreshToken:     "refresh-token-value",
		AccessExpiresAt:  now.Add(15 * time.Minute),
		RefreshExpiresAt: now.Add(30 * 24 * time.Hour),
	}}
	router := chi.NewRouter()
	New(stub, true, []string{"https://app.example"}, zerolog.Nop()).RegisterRoutes(router)

	request := httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(`{"username":"reader_one","email":"reader@example.com","password":"correct horse battery"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://app.example")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusCreated, response.Body.String())
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatalf("cookie count = %d, want 2", len(cookies))
	}
	byName := make(map[string]*http.Cookie, len(cookies))
	for _, cookie := range cookies {
		byName[cookie.Name] = cookie
		if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
			t.Errorf("cookie %q missing secure attributes: %#v", cookie.Name, cookie)
		}
	}
	if cookie := byName[accessCookieName]; cookie == nil || cookie.Path != "/" {
		t.Errorf("access cookie = %#v", cookie)
	}
	if cookie := byName[refreshCookieName]; cookie == nil || cookie.Path != refreshCookiePath {
		t.Errorf("refresh cookie = %#v", cookie)
	}
	if strings.Contains(response.Body.String(), stub.result.AccessToken) || strings.Contains(response.Body.String(), stub.result.RefreshToken) {
		t.Fatal("response body exposed a session token")
	}
}

func TestLoginRejectsUnapprovedOriginBeforeCallingService(t *testing.T) {
	stub := &stubAuthService{}
	router := chi.NewRouter()
	New(stub, false, []string{"https://app.example"}, zerolog.Nop()).RegisterRoutes(router)

	request := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"identifier":"reader_one","password":"password"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://attacker.example")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusForbidden)
	}
	if stub.loginCalls != 0 {
		t.Fatalf("login calls = %d, want 0", stub.loginCalls)
	}
}

type stubAuthService struct {
	result         service.SessionResult
	loginCalls     int
	emailAvailable bool
}

func (s *stubAuthService) Register(context.Context, string, string, string, string) (service.SessionResult, error) {
	return s.result, nil
}

func (s *stubAuthService) CheckUsernameAvailability(context.Context, string) (bool, error) {
	return true, nil
}

func (s *stubAuthService) CheckEmailAvailability(context.Context, string) (bool, error) {
	return s.emailAvailable, nil
}

func (s *stubAuthService) Login(context.Context, string, string) (service.SessionResult, error) {
	s.loginCalls++
	return s.result, nil
}

func (s *stubAuthService) LoginWithGoogle(context.Context, string) (service.SessionResult, error) {
	s.loginCalls++
	return s.result, nil
}

func (s *stubAuthService) Refresh(context.Context, string) (service.SessionResult, error) {
	return s.result, nil
}

func (s *stubAuthService) Logout(context.Context, string) error {
	return nil
}

func (s *stubAuthService) CurrentUser(context.Context, string) (service.Profile, error) {
	return s.result.User, nil
}

func (s *stubAuthService) ChangePassword(context.Context, string, string, string) error {
	return nil
}

func (s *stubAuthService) DeleteAccount(context.Context, string, string) error {
	return nil
}

func (s *stubAuthService) RequestPasswordReset(context.Context, string) error {
	return nil
}

func (s *stubAuthService) ResetPassword(context.Context, string, string) error {
	return nil
}

func TestAuthenticatedSessionClearingEndpoints(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		body       string
		wantStatus string
	}{
		{
			name:       "change password",
			path:       "/auth/change-password",
			body:       `{"current_password":"oldPassword123","new_password":"newPassword123"}`,
			wantStatus: `"status":"password_updated"`,
		},
		{
			name:       "delete account",
			path:       "/auth/delete-account",
			body:       `{"current_password":"oldPassword123"}`,
			wantStatus: `"status":"account_deleted"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub := &stubAuthService{result: service.SessionResult{
				User: service.Profile{ID: "7f5e4d3c-2b1a-4f09-8e7d-6c5b4a392817", Username: "reader_one"},
			}}
			router := chi.NewRouter()
			New(stub, true, []string{"https://app.example"}, zerolog.Nop()).RegisterRoutes(router)

			request := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Origin", "https://app.example")
			request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "valid-access-token"})

			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), tt.wantStatus) {
				t.Fatalf("unexpected body: %s", response.Body.String())
			}
			cookies := response.Result().Cookies()
			if len(cookies) != 2 {
				t.Fatalf("cookie count = %d, want 2", len(cookies))
			}
			for _, cookie := range cookies {
				if cookie.MaxAge != -1 || cookie.Value != "" {
					t.Errorf("cookie %q was not cleared: %#v", cookie.Name, cookie)
				}
			}
		})
	}
}

func TestPasswordResetEndpoints(t *testing.T) {
	stub := &stubAuthService{}
	router := chi.NewRouter()
	New(stub, true, []string{"https://app.example"}, zerolog.Nop()).RegisterRoutes(router)

	// Forgot password
	forgotReq := httptest.NewRequest(http.MethodPost, "/auth/forgot-password", strings.NewReader(`{"email":"reader@example.com"}`))
	forgotReq.Header.Set("Content-Type", "application/json")
	forgotReq.Header.Set("Origin", "https://app.example")
	forgotRes := httptest.NewRecorder()
	router.ServeHTTP(forgotRes, forgotReq)
	if forgotRes.Code != http.StatusOK {
		t.Fatalf("forgot-password status = %d, want %d", forgotRes.Code, http.StatusOK)
	}

	// Reset password
	resetReq := httptest.NewRequest(http.MethodPost, "/auth/reset-password", strings.NewReader(`{"token":"valid-token","new_password":"newPassword123"}`))
	resetReq.Header.Set("Content-Type", "application/json")
	resetReq.Header.Set("Origin", "https://app.example")
	resetRes := httptest.NewRecorder()
	router.ServeHTTP(resetRes, resetReq)
	if resetRes.Code != http.StatusOK {
		t.Fatalf("reset-password status = %d, want %d: %s", resetRes.Code, http.StatusOK, resetRes.Body.String())
	}
}

func TestLoginSupportsSameSiteNoneOption(t *testing.T) {
	stub := &stubAuthService{
		result: service.SessionResult{
			AccessToken:      "access-token",
			RefreshToken:     "refresh-token",
			AccessExpiresAt:  time.Now().Add(15 * time.Minute),
			RefreshExpiresAt: time.Now().Add(24 * time.Hour),
		},
	}
	router := chi.NewRouter()
	New(stub, false, []string{"https://app.example"}, zerolog.Nop(), WithSameSite(http.SameSiteNoneMode)).RegisterRoutes(router)

	request := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"identifier":"reader_one","password":"password"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://app.example")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	for _, cookie := range response.Result().Cookies() {
		if !cookie.Secure || cookie.SameSite != http.SameSiteNoneMode {
			t.Errorf("cookie %q expected secure with SameSite=None: %#v", cookie.Name, cookie)
		}
	}
}

func TestCheckEmailAvailabilityEndpoint(t *testing.T) {
	for _, wantAvailable := range []bool{true, false} {
		stub := &stubAuthService{emailAvailable: wantAvailable}
		router := chi.NewRouter()
		New(stub, false, []string{"https://app.example"}, zerolog.Nop()).RegisterRoutes(router)

		request := httptest.NewRequest(http.MethodGet, "/auth/email-availability?email=reader@example.com", nil)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)

		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
		}
		want := `"available":true`
		if !wantAvailable {
			want = `"available":false`
		}
		if !strings.Contains(response.Body.String(), want) {
			t.Fatalf("response body = %s, want %s", response.Body.String(), want)
		}
	}
}
