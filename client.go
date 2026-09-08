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
// The OAuth ID token expires after roughly one hour. The Session refreshes
// itself whenever a token is needed, so the same *Session can be handed to
// long-lived robot or pool objects without manual token management.
//
// A session can be persisted with json.Marshal and restored later with
// SessionFromJSON + NewClientFromSession, so users don't have to re-enter
// their password on every application start.
//
// # Reverse engineering
//
// Parts of this protocol are still undocumented. See REVERSE_ENGINEERING.md
// for the methodology used and instructions on capturing new traffic.
package iaqualink

import "context"

// Client is the top-level iAqualink client.
// Client is safe for concurrent use.
type Client struct {
	session *Session
}

// NewClient authenticates and returns a ready-to-use Client.
func NewClient(ctx context.Context, email, password string) (*Client, error) {
	s, err := Login(ctx, email, password)
	if err != nil {
		return nil, err
	}
	s.Email = email
	return &Client{session: s}, nil
}

// NewClientFromSession wraps a session restored with SessionFromJSON.
func NewClientFromSession(s *Session) (*Client, error) {
	if s == nil || s.RefreshToken == "" {
		return nil, ErrNotAuthenticated
	}
	return &Client{session: s}, nil
}

// Session returns the session. It refreshes its own token on use, so the
// pointer is safe to hold on to.
func (c *Client) Session() *Session { return c.session }

// EnsureFresh refreshes the token now if it is close to expiry. Calling it is
// optional — every token read refreshes as needed — but it lets callers
// surface an authentication failure up front.
func (c *Client) EnsureFresh(ctx context.Context) error {
	_, err := c.session.Token(ctx)
	return err
}

// ListDevices returns all devices registered to the account, refreshing the
// token if necessary.
func (c *Client) ListDevices(ctx context.Context) ([]DeviceInfo, error) {
	if err := c.EnsureFresh(ctx); err != nil {
		return nil, err
	}
	return ListDevices(ctx, c.session)
}
