// Package ws implements the Zodiac WebSocket API used for real-time device
// state streaming (prod-socket.zodiac-io.com/devices).
//
// The WebSocket API supports two actions:
//   - "subscribe": receive current state + streaming updates
//   - "setState": push desired state changes
package ws

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"nhooyr.io/websocket"
	"nhooyr.io/websocket/wsjson"
)

const DefaultEndpoint = "wss://prod-socket.zodiac-io.com/devices"

// Client manages a persistent WebSocket connection to a single device.
type Client struct {
	Endpoint string
	conn     *websocket.Conn
}

// Connect opens the WebSocket connection. Call Close when done.
func (c *Client) Connect(ctx context.Context, idToken string) error {
	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	opts := &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": {idToken},
		},
	}
	conn, _, err := websocket.Dial(ctx, endpoint, opts)
	if err != nil {
		return fmt.Errorf("ws: dial %s: %w", endpoint, err)
	}
	c.conn = conn
	return nil
}

// errNotConnected is returned when a method is called before Connect succeeded.
var errNotConnected = errors.New("ws: not connected")

// Close gracefully closes the connection.
func (c *Client) Close() error {
	if c.conn == nil {
		return nil
	}
	return c.conn.Close(websocket.StatusNormalClosure, "")
}

// --- Outgoing messages ---

// SubscribeRequest asks the server to stream state for a device.
type SubscribeRequest struct {
	Action    string           `json:"action"`
	Version   int              `json:"version"`
	Namespace string           `json:"namespace"`
	Service   string           `json:"service"`
	Target    string           `json:"target"`
	Payload   SubscribePayload `json:"payload"`
}

type SubscribePayload struct {
	UserID string `json:"userId"`
}

// Subscribe sends a subscribe message for the given device and user.
func (c *Client) Subscribe(ctx context.Context, userID, deviceSerial string) error {
	msg := SubscribeRequest{
		Action:    "subscribe",
		Version:   1,
		Namespace: "authorization",
		Service:   "Authorization",
		Target:    deviceSerial,
		Payload:   SubscribePayload{UserID: userID},
	}
	if c.conn == nil {
		return errNotConnected
	}
	return wsjson.Write(ctx, c.conn, msg)
}

// SetStateRequest pushes desired state changes to a device.
type SetStateRequest struct {
	Action    string          `json:"action"`
	Version   int             `json:"version"`
	Namespace string          `json:"namespace"`
	Service   string          `json:"service"`
	Target    string          `json:"target"`
	Payload   SetStatePayload `json:"payload"`
}

type SetStatePayload struct {
	State       map[string]any `json:"state"`
	ClientToken string         `json:"clientToken"`
}

// SetState pushes a desired-state update. namespace is the device type
// (e.g. "cyclonext"). state should be {"desired": {"equipment": {...}}}.
func (c *Client) SetState(ctx context.Context, userID, deviceSerial, namespace string, desired map[string]any) error {
	if c.conn == nil {
		return errNotConnected
	}
	token, err := newClientToken(userID)
	if err != nil {
		return fmt.Errorf("ws: generate client token: %w", err)
	}
	msg := SetStateRequest{
		Action:    "setState",
		Version:   1,
		Namespace: namespace,
		Service:   "StateController",
		Target:    deviceSerial,
		Payload: SetStatePayload{
			State:       map[string]any{"desired": desired},
			ClientToken: token,
		},
	}
	return wsjson.Write(ctx, c.conn, msg)
}

// --- Incoming messages ---

// Envelope is the outer wrapper of all messages received from the server.
type Envelope struct {
	Service   string          `json:"service"`
	Target    string          `json:"target"`
	Namespace string          `json:"namespace"`
	Event     string          `json:"event"`
	Version   int             `json:"version"`
	Payload   json.RawMessage `json:"payload"`
}

// ReadMessage reads the next message from the server.
func (c *Client) ReadMessage(ctx context.Context) (*Envelope, error) {
	if c.conn == nil {
		return nil, errNotConnected
	}
	var env Envelope
	if err := wsjson.Read(ctx, c.conn, &env); err != nil {
		return nil, fmt.Errorf("ws: read: %w", err)
	}
	return &env, nil
}

// ReadLoop calls fn for every incoming message until ctx is cancelled or an
// error occurs. fn returning a non-nil error terminates the loop.
func (c *Client) ReadLoop(ctx context.Context, fn func(*Envelope) error) error {
	for {
		env, err := c.ReadMessage(ctx)
		if err != nil {
			return err
		}
		if err := fn(env); err != nil {
			return err
		}
	}
}

// newClientToken produces a cryptographically random token matching the format
// the iAqualink app uses: "${userId}|<random>|<random>".
func newClientToken(userID string) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	part1 := base64.RawURLEncoding.EncodeToString(buf)
	ts := fmt.Sprintf("%d", time.Now().UnixNano())
	return fmt.Sprintf("%s|%s|%s", userID, part1, ts), nil
}
