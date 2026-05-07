package iaqualink

import "errors"

// Sentinel errors for common conditions.
var (
	// ErrNotAuthenticated is returned when an operation requires login first.
	ErrNotAuthenticated = errors.New("iaqualink: not authenticated")

	// ErrTokenExpired is returned when the session token has expired and a
	// refresh is needed.
	ErrTokenExpired = errors.New("iaqualink: token expired")

	// ErrDeviceOffline is returned when the device is not reachable.
	ErrDeviceOffline = errors.New("iaqualink: device offline")

	// ErrUnsupportedDevice is returned when an operation is called on a device
	// type that does not support it.
	ErrUnsupportedDevice = errors.New("iaqualink: unsupported device type")

	// ErrUnknownResponse is returned when the server returns a response that
	// the library does not recognize. This typically means a new API variant
	// needs to be reverse-engineered.
	ErrUnknownResponse = errors.New("iaqualink: unknown response — capture traffic and open an issue")
)
