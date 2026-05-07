// Package iarapi implements the low-level iAqualink REST API
// (r-api.iaqualink.net). This is the legacy API used for pool/spa
// controllers and i2d_robot devices.
package iarapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const (
	DefaultBase = "https://r-api.iaqualink.net"
	APIKey      = "EOOEMOW4YR6QNB07"
)

// Client is a thin HTTP wrapper around the legacy iAqualink REST API.
type Client struct {
	Base       string
	HTTPClient *http.Client
}

func New() *Client {
	return &Client{
		Base:       DefaultBase,
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// DeviceInfo describes one device returned by /devices.json.
type DeviceInfo struct {
	ID                    int        `json:"id"`
	SerialNumber          string     `json:"serial_number"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
	Name                  string     `json:"name"`
	DeviceType            string     `json:"device_type"`
	OwnerID               int        `json:"owner_id"`
	Updating              bool       `json:"updating"`
	FirmwareVersion       *string    `json:"firmware_version"`
	TargetFirmwareVersion *string    `json:"target_firmware_version"`
	UpdateFirmwareStartAt *time.Time `json:"update_firmware_start_at"`
	LastActivityAt        *time.Time `json:"last_activity_at"`
}

func (c *Client) ListDevices(ctx context.Context, userID, authToken string) ([]DeviceInfo, error) {
	q := url.Values{
		"api_key":              {APIKey},
		"authentication_token": {authToken},
		"user_id":              {userID},
	}
	var out []DeviceInfo
	if err := c.get(ctx, "/devices.json", q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CommandResponse is returned by execute_read_command.json.
type CommandResponse struct {
	Command struct {
		Request  string `json:"request"`
		Response string `json:"response"`
	} `json:"command"`
	RequestID string `json:"requestID"`
}

// ExecuteCommand sends a command to an i2d_robot device and returns the
// raw hex response string. Use hexcmd to decode the response.
//
// Known commands: see hexcmd.Command* constants.
func (c *Client) ExecuteCommand(ctx context.Context, deviceSerial, userID, authToken, command, params string) (*CommandResponse, error) {
	q := url.Values{
		"api_key":              {APIKey},
		"authentication_token": {authToken},
		"user_id":              {userID},
		"command":              {command},
		"params":               {params},
	}
	var out CommandResponse
	path := fmt.Sprintf("/devices/%s/execute_read_command.json", deviceSerial)
	if err := c.get(ctx, path, q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// --- transport helpers ---

func (c *Client) base() string {
	if c.Base != "" {
		return c.Base
	}
	return DefaultBase
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	u := c.base() + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	hc := c.HTTPClient
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &APIError{StatusCode: resp.StatusCode, Body: string(data)}
	}
	return json.Unmarshal(data, out)
}

// APIError is returned when the server responds with a non-2xx status.
type APIError struct {
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("iarapi: HTTP %d: %s", e.StatusCode, e.Body)
}
