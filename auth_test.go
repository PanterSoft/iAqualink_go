package iaqualink

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// serve starts a stub Zodiac API returning body for every request.
func serve(t *testing.T, body string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	old := zodiacBase
	zodiacBase = srv.URL
	t.Cleanup(func() { zodiacBase = old })
}

func TestTokenRefreshesOnceWhenStale(t *testing.T) {
	serve(t, `{"userPoolOAuth":{"IdToken":"new","AccessToken":"a","ExpiresIn":3600}}`)
	s := &Session{Email: "e", RefreshToken: "r", IDToken: "old", ExpiresAt: time.Now()}

	// Concurrent readers must not race and must all see the refreshed token.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok, err := s.Token(context.Background())
			if err != nil || tok != "new" {
				t.Errorf("Token() = %q, %v; want \"new\", nil", tok, err)
			}
		}()
	}
	wg.Wait()
	if time.Until(s.ExpiresAt) < 30*time.Minute {
		t.Errorf("ExpiresAt not extended: %v", s.ExpiresAt)
	}
}

func TestTokenRejectsUselessRefresh(t *testing.T) {
	// Empty token / zero ExpiresIn must fail instead of looping forever.
	serve(t, `{"userPoolOAuth":{"IdToken":"","ExpiresIn":0}}`)
	s := &Session{Email: "e", RefreshToken: "r", ExpiresAt: time.Now()}
	if _, err := s.Token(context.Background()); err == nil {
		t.Fatal("Token() = nil error; want failure on empty refresh response")
	}
}

func TestTokenNoRefreshTokenIsNotAuthenticated(t *testing.T) {
	s := &Session{ExpiresAt: time.Now()}
	if _, err := s.Token(context.Background()); err != ErrNotAuthenticated {
		t.Fatalf("Token() err = %v; want ErrNotAuthenticated", err)
	}
}
