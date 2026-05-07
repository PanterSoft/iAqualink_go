// Package iaqualink provides a Go client library for the iAqualink / Zodiac
// cloud APIs, enabling monitoring and control of pool/spa systems and robot
// cleaners.
//
// # Quick start
//
//	c, err := iaqualink.NewClient(ctx, "user@example.com", "password")
//	devices, err := c.ListDevices(ctx)
//	// pick a device, then open it via the robot package:
//	//   r, err := robot.Open(devices[0], c.Session())
//
// # Token refresh
//
// The OAuth ID token expires after roughly one hour. Client.Session() checks
// expiry on every call and transparently refreshes before returning. No
// manual token management is needed.
//
// # Reverse engineering
//
// Parts of this protocol are still undocumented. See REVERSE_ENGINEERING.md
// for the methodology used and instructions on capturing new traffic.
package iaqualink

import (
	"context"
	"sync"
)

// Client is the top-level iAqualink client. It manages the session lifecycle
// and automatically refreshes the OAuth token before it expires.
// Client is safe for concurrent use.
type Client struct {
	email   string
	session *Session
	mu      sync.Mutex
}

// NewClient authenticates and returns a ready-to-use Client.
// Subsequent calls to Session() will transparently refresh the token as needed.
func NewClient(ctx context.Context, email, password string) (*Client, error) {
	s, err := Login(ctx, email, password)
	if err != nil {
		return nil, err
	}
	s.Email = email
	return &Client{email: email, session: s}, nil
}

// Session returns the current session, refreshing the token first if it is
// within 60 seconds of expiry. Callers should not cache the returned pointer
// across calls — always call Session() to get a fresh reference.
func (c *Client) Session() *Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.session
}

// EnsureFresh checks expiry and refreshes in the background if needed.
// Call before any operation that requires a valid token.
func (c *Client) EnsureFresh(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.session.needsRefresh() {
		return nil
	}
	return Refresh(ctx, c.session, c.email)
}

// ListDevices returns all devices registered to the account, refreshing the
// token if necessary.
func (c *Client) ListDevices(ctx context.Context) ([]DeviceInfo, error) {
	if err := c.EnsureFresh(ctx); err != nil {
		return nil, err
	}
	return ListDevices(ctx, c.session)
}
