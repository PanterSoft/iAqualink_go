// Package pool will provide high-level control for Jandy AquaLink RS pool and
// spa controllers.
//
// # Status
//
// This package is a placeholder. The AquaLink RS protocol uses the legacy
// iAqualink REST API (r-api.iaqualink.net) but the specific command set for
// pool/spa equipment has not yet been reverse-engineered.
//
// Known device types in this family: "aqd" (AquaLink Director).
//
// To contribute captures or command decoding, follow the workflow in
// REVERSE_ENGINEERING.md with a pool/spa controller connected to iAqualink.
package pool

import (
	"context"
	"fmt"

	iaqualink "github.com/PanterSoft/iAqualink_go"
	"github.com/PanterSoft/iAqualink_go/internal/iarapi"
)

// Known device types for pool/spa controllers.
const (
	DeviceTypeAQD = "aqd" // AquaLink Director (pool/spa controller)
)

// Controller represents an AquaLink RS pool/spa controller.
// Most of its API is not yet documented; use RawCommand to explore.
type Controller struct {
	info    iaqualink.DeviceInfo
	session *iaqualink.Session
	api     *iarapi.Client
}

// New returns a Controller for the given device.
// Returns ErrUnsupportedDevice if the device type is not a known controller.
func New(info iaqualink.DeviceInfo, s *iaqualink.Session) (*Controller, error) {
	switch info.DeviceType {
	case DeviceTypeAQD:
		// supported
	default:
		return nil, fmt.Errorf("%w: %q is not a known pool controller type", iaqualink.ErrUnsupportedDevice, info.DeviceType)
	}
	if s == nil {
		return nil, iaqualink.ErrNotAuthenticated
	}
	return &Controller{info: info, session: s, api: iarapi.New()}, nil
}

func (c *Controller) Info() iaqualink.DeviceInfo { return c.info }

// RawCommand sends a raw command string to the device and returns the hex
// response. Use this to explore undocumented commands during reverse
// engineering. Capture the results and add them to REVERSE_ENGINEERING.md.
func (c *Controller) RawCommand(ctx context.Context, command, params string) (string, error) {
	resp, err := c.api.ExecuteCommand(ctx,
		c.info.SerialNumber, c.session.UserID, c.session.AuthenticationToken,
		command, params)
	if err != nil {
		return "", err
	}
	return resp.Command.Response, nil
}
