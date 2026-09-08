package iaqualink

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/PanterSoft/iAqualink_go/internal/zodiacapi"
)

// refreshMargin is how early we refresh before the token actually expires.
const refreshMargin = 60 * time.Second

// zodiacBase is the API endpoint; overridden in tests.
var zodiacBase = zodiacapi.DefaultBase

func newZodiac() *zodiacapi.Client {
	c := zodiacapi.New()
	c.Base = zodiacBase
	return c
}

// Session holds all credentials obtained from a successful login.
// It bundles the legacy iAqualink token and the OAuth tokens for the
// newer Zodiac API into one struct.
//
// Sessions can be persisted to disk via MarshalJSON / UnmarshalJSON so that
// users don't have to re-enter their password on every application start.
type Session struct {
	// mu guards the mutable OAuth fields against concurrent refresh.
	mu sync.Mutex

	Email  string `json:"email"`
	UserID string `json:"user_id"`

	// Legacy credentials used by the iAqualink REST API.
	AuthenticationToken string `json:"authentication_token"`

	// OAuth credentials used by the Zodiac REST and WebSocket APIs.
	// Read them through Token; direct field access races with a refresh.
	IDToken      string    `json:"id_token"`
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// IsExpired reports whether the OAuth ID token is past its expiry time.
func (s *Session) IsExpired() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Now().After(s.ExpiresAt)
}

// Token returns the OAuth ID token, refreshing it first if it has expired or
// is within refreshMargin of expiry. Safe for concurrent use.
func (s *Session) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.needsRefreshLocked() {
		if err := s.refreshLocked(ctx); err != nil {
			return "", err
		}
	}
	return s.IDToken, nil
}

// needsRefreshLocked reports whether the token should be refreshed now.
// Returns true when the token has expired or is within refreshMargin.
func (s *Session) needsRefreshLocked() bool {
	return time.Until(s.ExpiresAt) < refreshMargin
}

func (s *Session) refreshLocked(ctx context.Context) error {
	if s.RefreshToken == "" {
		return ErrNotAuthenticated
	}
	resp, err := newZodiac().Refresh(ctx, s.Email, s.RefreshToken)
	if err != nil {
		return fmt.Errorf("iaqualink: refresh: %w", err)
	}
	// Reject a useless response rather than storing an empty token with an
	// already-elapsed expiry, which would refresh-loop forever.
	if resp.UserPoolOAuth.IDToken == "" || resp.UserPoolOAuth.ExpiresIn <= 0 {
		return fmt.Errorf("iaqualink: refresh: %w", ErrUnknownResponse)
	}
	s.IDToken = resp.UserPoolOAuth.IDToken
	s.AccessToken = resp.UserPoolOAuth.AccessToken
	s.ExpiresAt = time.Now().Add(time.Duration(resp.UserPoolOAuth.ExpiresIn) * time.Second)
	return nil
}

// Login authenticates with the Zodiac/iAqualink cloud and returns a Session.
func Login(ctx context.Context, email, password string) (*Session, error) {
	zc := newZodiac()
	resp, err := zc.Login(ctx, email, password)
	if err != nil {
		return nil, fmt.Errorf("iaqualink: login: %w", err)
	}
	userID, err := extractUserID(resp.ID)
	if err != nil {
		return nil, fmt.Errorf("iaqualink: login: %w", err)
	}
	// A 2xx with no tokens means the response shape changed; fail here rather
	// than handing back a Session that silently fails on every later call.
	if resp.UserPoolOAuth.IDToken == "" || resp.UserPoolOAuth.RefreshToken == "" {
		return nil, fmt.Errorf("iaqualink: login: %w", ErrUnknownResponse)
	}
	return &Session{
		Email:               email,
		UserID:              userID,
		AuthenticationToken: resp.AuthenticationToken,
		IDToken:             resp.UserPoolOAuth.IDToken,
		AccessToken:         resp.UserPoolOAuth.AccessToken,
		RefreshToken:        resp.UserPoolOAuth.RefreshToken,
		ExpiresAt:           time.Now().Add(time.Duration(resp.UserPoolOAuth.ExpiresIn) * time.Second),
	}, nil
}

// Refresh obtains a new IDToken and AccessToken using the stored RefreshToken.
// The Session is updated in-place; RefreshToken itself does not change.
// email may be empty when the session already carries one.
func Refresh(ctx context.Context, s *Session, email string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if email != "" {
		s.Email = email
	}
	return s.refreshLocked(ctx)
}

// SessionFromJSON deserialises a session that was previously saved with json.Marshal.
// After loading, call EnsureFresh to refresh the token if it has expired.
func SessionFromJSON(data []byte) (*Session, error) {
	var s Session
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("iaqualink: decode session: %w", err)
	}
	if s.RefreshToken == "" {
		return nil, fmt.Errorf("iaqualink: session missing refresh token")
	}
	return &s, nil
}

// extractUserID handles the fact that the "id" field can be a JSON string or number.
func extractUserID(raw json.RawMessage) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s, nil
	}
	var n float64
	if err := json.Unmarshal(raw, &n); err == nil {
		return fmt.Sprintf("%.0f", n), nil
	}
	return "", fmt.Errorf("cannot parse user id from %s", raw)
}
