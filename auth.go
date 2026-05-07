package iaqualink

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/PanterSoft/iAqualink_go/internal/zodiacapi"
)

// refreshMargin is how early we refresh before the token actually expires.
const refreshMargin = 60 * time.Second

// Session holds all credentials obtained from a successful login.
// It bundles the legacy iAqualink token and the OAuth tokens for the
// newer Zodiac API into one struct.
//
// Sessions can be persisted to disk via MarshalJSON / UnmarshalJSON so that
// users don't have to re-enter their password on every application start.
type Session struct {
	Email  string `json:"email"`
	UserID string `json:"user_id"`

	// Legacy credentials used by the iAqualink REST API.
	AuthenticationToken string `json:"authentication_token"`

	// OAuth credentials used by the Zodiac REST and WebSocket APIs.
	IDToken      string    `json:"id_token"`
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// IsExpired reports whether the OAuth ID token is past its expiry time.
func (s *Session) IsExpired() bool {
	return time.Now().After(s.ExpiresAt)
}

// needsRefresh reports whether the token should be refreshed now.
// Returns true when the token has expired or is within refreshMargin.
func (s *Session) needsRefresh() bool {
	return time.Until(s.ExpiresAt) < refreshMargin
}

// Login authenticates with the Zodiac/iAqualink cloud and returns a Session.
func Login(ctx context.Context, email, password string) (*Session, error) {
	zc := zodiacapi.New()
	resp, err := zc.Login(ctx, email, password)
	if err != nil {
		return nil, fmt.Errorf("iaqualink: login: %w", err)
	}
	userID, err := extractUserID(resp.ID)
	if err != nil {
		return nil, fmt.Errorf("iaqualink: login: %w", err)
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
func Refresh(ctx context.Context, s *Session, email string) error {
	if s.RefreshToken == "" {
		return ErrNotAuthenticated
	}
	zc := zodiacapi.New()
	resp, err := zc.Refresh(ctx, email, s.RefreshToken)
	if err != nil {
		return fmt.Errorf("iaqualink: refresh: %w", err)
	}
	s.IDToken = resp.UserPoolOAuth.IDToken
	s.AccessToken = resp.UserPoolOAuth.AccessToken
	s.ExpiresAt = time.Now().Add(time.Duration(resp.UserPoolOAuth.ExpiresIn) * time.Second)
	return nil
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
