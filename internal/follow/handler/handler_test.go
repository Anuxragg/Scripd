package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"
	authmiddleware "github.com/scripd-app/scripd/internal/auth/middleware"
	"github.com/scripd-app/scripd/internal/follow"
)

type stubFollowService struct {
	followCalls   int
	unfollowCalls int
	lastViewerID  string
	isFollowing   bool
	followers     []follow.FollowUser
}

func (s *stubFollowService) Follow(_ context.Context, followerID, _ string) error {
	s.followCalls++
	s.lastViewerID = followerID
	s.isFollowing = true
	return nil
}

func (s *stubFollowService) Unfollow(_ context.Context, followerID, _ string) error {
	s.unfollowCalls++
	s.lastViewerID = followerID
	s.isFollowing = false
	return nil
}

func (s *stubFollowService) GetStatus(_ context.Context, viewerID, _ string) (follow.FollowStatus, error) {
	s.lastViewerID = viewerID
	return follow.FollowStatus{
		IsFollowing:    viewerID != "" && s.isFollowing,
		FollowersCount: 1,
		FollowingCount: 0,
	}, nil
}

func (s *stubFollowService) ListFollowers(_ context.Context, _ string, _ int) ([]follow.FollowUser, error) {
	return s.followers, nil
}

func (s *stubFollowService) ListFollowing(_ context.Context, _ string, _ int) ([]follow.FollowUser, error) {
	return []follow.FollowUser{}, nil
}

func TestGetStatusUsesOptionalUserMiddleware(t *testing.T) {
	stub := &stubFollowService{isFollowing: true}
	requireUser := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(authmiddleware.WithUserID(r.Context(), "viewer-123")))
		})
	}
	optionalUser := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Test-Auth") == "1" {
				r = r.WithContext(authmiddleware.WithUserID(r.Context(), "viewer-123"))
			}
			next.ServeHTTP(w, r)
		})
	}

	router := chi.NewRouter()
	New(stub, requireUser, optionalUser, zerolog.Nop()).RegisterRoutes(router)

	// Authenticated viewer gets is_following: true
	req := httptest.NewRequest(http.MethodGet, "/users/reader_two/follow-status", nil)
	req.Header.Set("X-Test-Auth", "1")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusOK)
	}
	var payload struct {
		Data follow.FollowStatus `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if stub.lastViewerID != "viewer-123" || !payload.Data.IsFollowing {
		t.Fatalf("got viewer=%q isFollowing=%v, want viewer-123 and true", stub.lastViewerID, payload.Data.IsFollowing)
	}

	// Anonymous viewer gets is_following: false
	anonReq := httptest.NewRequest(http.MethodGet, "/users/reader_two/follow-status", nil)
	anonRes := httptest.NewRecorder()
	router.ServeHTTP(anonRes, anonReq)
	if anonRes.Code != http.StatusOK {
		t.Fatalf("anon status = %d, want %d", anonRes.Code, http.StatusOK)
	}
	if err := json.Unmarshal(anonRes.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode anon response: %v", err)
	}
	if stub.lastViewerID != "" || payload.Data.IsFollowing {
		t.Fatalf("got anon viewer=%q isFollowing=%v, want empty and false", stub.lastViewerID, payload.Data.IsFollowing)
	}
}

func TestListFollowersReturnsFollowerNotificationData(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	stub := &stubFollowService{
		followers: []follow.FollowUser{
			{
				ID:          "user-1",
				Username:    "new_reader",
				DisplayName: "New Reader",
				FollowedAt:  now,
			},
		},
	}
	noopAuth := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(authmiddleware.WithUserID(r.Context(), "viewer-123")))
		})
	}
	router := chi.NewRouter()
	New(stub, noopAuth, nil, zerolog.Nop()).RegisterRoutes(router)

	req := httptest.NewRequest(http.MethodGet, "/users/target_user/followers", nil)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusOK)
	}
	var payload struct {
		Data []follow.FollowUser `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode followers: %v", err)
	}
	if len(payload.Data) != 1 || payload.Data[0].Username != "new_reader" {
		t.Fatalf("unexpected followers payload: %#v", payload.Data)
	}
}
