// Package zodiacapi implements the low-level Zodiac cloud REST API
// (prod.zodiac-io.com). This API serves newer robot-type devices.
package zodiacapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	DefaultBase = "https://prod.zodiac-io.com"
	APIKey      = "EOOEMOW4YR6QNB07"
)

// Client is a thin HTTP wrapper around the Zodiac REST API.
// All methods require a valid IDToken from a prior Login call.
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

// LoginRequest is the payload for POST /users/v1/login.
type LoginRequest struct {
	APIKey   string `json:"apiKey"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// LoginResponse is the relevant subset of the login response.
type LoginResponse struct {
	AuthenticationToken string          `json:"authentication_token"`
	Email               string          `json:"email"`
	ID                  json.RawMessage `json:"id"` // string or number
	SessionID           string          `json:"session_id"`
	CognitoPool         struct {
		AppClientID string `json:"appClientId"`
		PoolID      string `json:"poolId"`
		Region      string `json:"region"`
	} `json:"cognitoPool"`
	Credentials struct {
		AccessKeyID  string `json:"AccessKeyId"`
		Expiration   string `json:"Expiration"`
		IdentityID   string `json:"IdentityId"`
		SecretKey    string `json:"SecretKey"`
		SessionToken string `json:"SessionToken"`
	} `json:"credentials"`
	UserPoolOAuth struct {
		AccessToken  string `json:"AccessToken"`
		ExpiresIn    int    `json:"ExpiresIn"`
		IDToken      string `json:"IdToken"`
		RefreshToken string `json:"RefreshToken"`
		TokenType    string `json:"TokenType"`
	} `json:"userPoolOAuth"`
}

func (c *Client) Login(ctx context.Context, email, password string) (*LoginResponse, error) {
	body := LoginRequest{APIKey: APIKey, Email: email, Password: password}
	var out LoginResponse
	if err := c.post(ctx, "/users/v1/login", "", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RefreshResponse mirrors the relevant fields of LoginResponse without RefreshToken.
type RefreshResponse = LoginResponse

func (c *Client) Refresh(ctx context.Context, email, refreshToken string) (*RefreshResponse, error) {
	body := map[string]string{"email": email, "refresh_token": refreshToken}
	var out RefreshResponse
	if err := c.post(ctx, "/users/v1/refresh", "", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ShadowState is the device shadow returned by GET /devices/v2/{device}/shadow.
type ShadowState struct {
	DeviceID string          `json:"deviceId"`
	State    json.RawMessage `json:"state"`
	Metadata json.RawMessage `json:"metadata"`
	Version  int             `json:"version"`
}

// GetShadowV1 reads the shadow from the v1 route. Newer device families
// (e.g. "zs500" heat pumps) reject v2 with "missing signature" and are only
// readable here; cyclonext robots use GetShadow (v2).
func (c *Client) GetShadowV1(ctx context.Context, idToken, deviceSerial string) (*ShadowState, error) {
	var out ShadowState
	if err := c.get(ctx, fmt.Sprintf("/devices/v1/%s/shadow", deviceSerial), idToken, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetShadow(ctx context.Context, idToken, deviceSerial string) (*ShadowState, error) {
	var out ShadowState
	if err := c.get(ctx, fmt.Sprintf("/devices/v2/%s/shadow", deviceSerial), idToken, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetShadowRequest updates desired state. The state field should match the
// device's equipment schema: {"state": {"desired": {"equipment": {...}}}}
func (c *Client) SetShadow(ctx context.Context, idToken, deviceSerial string, desiredState map[string]any) (*ShadowState, error) {
	var out ShadowState
	if err := c.post(ctx, fmt.Sprintf("/devices/v1/%s/shadow", deviceSerial), idToken, desiredState, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// FeaturesResponse lists features a device supports.
type FeaturesResponse struct {
	DeviceID string   `json:"deviceId"`
	Features []string `json:"features"`
	ID       string   `json:"id"`
	Model    string   `json:"model"`
}

func (c *Client) GetFeatures(ctx context.Context, idToken, deviceSerial string) (*FeaturesResponse, error) {
	var out FeaturesResponse
	if err := c.get(ctx, fmt.Sprintf("/devices/v2/%s/features", deviceSerial), idToken, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OTAResponse describes whether the device has a firmware update available.
type OTAResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *Client) CheckOTA(ctx context.Context, idToken, deviceSerial, deviceType string) (*OTAResponse, error) {
	body := map[string]string{"deviceType": deviceType, "forceOTA": "true"}
	var out OTAResponse
	if err := c.post(ctx, fmt.Sprintf("/devices/v1/%s/ota", deviceSerial), idToken, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SiteResponse holds timezone information for the device's site.
type SiteResponse struct {
	DaylightSavings int    `json:"daylight_savings"`
	TimeZone        string `json:"time_zone"`
}

func (c *Client) GetSite(ctx context.Context, idToken, deviceSerial string) (*SiteResponse, error) {
	var out SiteResponse
	if err := c.get(ctx, fmt.Sprintf("/devices/v2/%s/site", deviceSerial), idToken, &out); err != nil {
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

func (c *Client) get(ctx context.Context, path, idToken string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+path, nil)
	if err != nil {
		return err
	}
	if idToken != "" {
		req.Header.Set("Authorization", idToken)
	}
	return c.do(req, out)
}

func (c *Client) post(ctx context.Context, path, idToken string, body, out any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+path, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if idToken != "" {
		req.Header.Set("Authorization", idToken)
	}
	return c.do(req, out)
}

func (c *Client) do(req *http.Request, out any) error {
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
	return fmt.Sprintf("zodiacapi: HTTP %d: %s", e.StatusCode, e.Body)
}
