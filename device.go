package iaqualink

import (
	"context"
	"fmt"
	"time"

	"github.com/PanterSoft/iAqualink_go/internal/iarapi"
)

// DeviceType constants for known device families.
const (
	DeviceTypeCycloneXT = "cyclonext"  // Zodiac Voyager and similar robot cleaners
	DeviceTypeI2DRobot  = "i2d_robot"  // Polaris IQ series robot cleaners
	DeviceTypeEXO       = "exo"        // Chlorinator
)

// DeviceInfo holds metadata about a registered device.
type DeviceInfo struct {
	ID           int
	SerialNumber string
	Name         string
	DeviceType   string

	FirmwareVersion       *string
	TargetFirmwareVersion *string
	UpdateFirmwareStartAt *time.Time
	LastActivityAt        *time.Time
}

// Device is the common interface implemented by all device types.
// Use a type assertion (or the device's DeviceType field) to access
// device-specific APIs.
type Device interface {
	Info() DeviceInfo
}

// ListDevices returns all devices registered to the account.
func ListDevices(ctx context.Context, s *Session) ([]DeviceInfo, error) {
	if s == nil || s.AuthenticationToken == "" {
		return nil, ErrNotAuthenticated
	}
	c := iarapi.New()
	raw, err := c.ListDevices(ctx, s.UserID, s.AuthenticationToken)
	if err != nil {
		return nil, fmt.Errorf("iaqualink: list devices: %w", err)
	}
	out := make([]DeviceInfo, len(raw))
	for i, r := range raw {
		out[i] = DeviceInfo{
			ID:                    r.ID,
			SerialNumber:          r.SerialNumber,
			Name:                  r.Name,
			DeviceType:            r.DeviceType,
			FirmwareVersion:       r.FirmwareVersion,
			TargetFirmwareVersion: r.TargetFirmwareVersion,
			UpdateFirmwareStartAt: r.UpdateFirmwareStartAt,
			LastActivityAt:        r.LastActivityAt,
		}
	}
	return out, nil
}
