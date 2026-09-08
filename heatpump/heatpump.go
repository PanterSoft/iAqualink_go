// Package heatpump provides high-level control for Zodiac pool heat pumps
// (DeviceType "zs500", sold as the Z550iQ / ZS500 series).
//
// # Protocol notes
//
// Unlike the cyclonext robots, this family is served by the *v1* shadow route:
// GET /devices/v2/{sn}/shadow returns "missing signature", while
// GET /devices/v1/{sn}/shadow returns the state. Writes go to
// POST /devices/v1/{sn}/shadow with {"state":{"desired":{"equipment":{"hp_0":…}}}}.
// The device does not stream over the Zodiac WebSocket, so poll GetState.
//
// Temperatures are transported as tenths of a degree Celsius (300 == 30.0 °C)
// and converted by this package.
//
// # Field semantics
//
// Decoded by A/B testing against a Z550iQ-MD4: driving the unit from the
// iAqualink app and diffing the shadow. See REVERSE_ENGINEERING.md.
//
//	state -> power           1 = on, 0 = off
//	st    -> mode            0 = Boost, 1 = Eco, 2 = Smart
//	cl    -> cooling allowed 1 = may cool, 0 = heat only
//	status                   0 = off, 1 = idle, 2 = active
//
// "hp" is believed to be heating priority but could not be exercised on the
// reference unit, so it is passed through untyped. Use Raw for anything else.
package heatpump

import (
	"context"
	"encoding/json"
	"fmt"

	iaqualink "github.com/PanterSoft/iAqualink_go"
	"github.com/PanterSoft/iAqualink_go/internal/zodiacapi"
)

// equipmentKey is the shadow key holding heat pump state.
const equipmentKey = "hp_0"

// Mode is the operating mode, transported in the "st" field.
type Mode int

const (
	ModeBoost Mode = 0 // maximum output
	ModeEco   Mode = 1 // lowest compressor speed, quietest
	ModeSmart Mode = 2 // adaptive
)

func (m Mode) String() string {
	switch m {
	case ModeBoost:
		return "boost"
	case ModeEco:
		return "eco"
	case ModeSmart:
		return "smart"
	default:
		return fmt.Sprintf("unknown(%d)", int(m))
	}
}

// Valid reports whether m is a mode the device accepts.
func (m Mode) Valid() bool { return m == ModeBoost || m == ModeEco || m == ModeSmart }

// Activity is the reported run state, transported in the "status" field.
type Activity int

const (
	ActivityOff    Activity = 0 // powered down
	ActivityIdle   Activity = 1 // powered, fan and compressor stopped
	ActivityActive Activity = 2 // fan and/or compressor running
)

func (a Activity) String() string {
	switch a {
	case ActivityOff:
		return "off"
	case ActivityIdle:
		return "idle"
	case ActivityActive:
		return "active"
	default:
		return fmt.Sprintf("unknown(%d)", int(a))
	}
}

// HeatPump controls a Zodiac zs500-family pool heat pump.
type HeatPump struct {
	info    iaqualink.DeviceInfo
	session *iaqualink.Session
	zapi    *zodiacapi.Client
}

// New wraps a DeviceInfo for heat pump control.
// Returns ErrUnsupportedDevice if info.DeviceType is not "zs500".
func New(info iaqualink.DeviceInfo, s *iaqualink.Session) (*HeatPump, error) {
	if info.DeviceType != iaqualink.DeviceTypeZS500 {
		return nil, fmt.Errorf("%w: %q", iaqualink.ErrUnsupportedDevice, info.DeviceType)
	}
	if s == nil {
		return nil, iaqualink.ErrNotAuthenticated
	}
	return &HeatPump{info: info, session: s, zapi: zodiacapi.New()}, nil
}

func (h *HeatPump) Info() iaqualink.DeviceInfo { return h.info }

// State is the decoded heat pump state. Temperatures are in degrees Celsius.
type State struct {
	// Identity.
	SerialNumber    string // the heat pump's own serial, distinct from the connectivity module's
	Model           string // e.g. "MD4"
	EquipmentType   string // e.g. "HEAT_PUMP"
	FirmwareVersion string
	HeatingCapacity string // e.g. "4 kW"

	// Temperatures.
	TargetTemp float64 // setpoint
	WaterTemp  float64
	AirTemp    float64
	WaterOK    bool // water sensor reports "connected"
	AirOK      bool // air sensor reports "connected"

	// Controls.
	Power bool // the unit is switched on
	Mode  Mode

	// CoolingEnabled permits the unit to actively cool when the water is
	// above TargetTemp. It is a permission, not a mode: with it off the unit
	// only heats and simply idles once the water is warm enough.
	CoolingEnabled bool

	// Running state.
	Activity        Activity
	FanRPM          int
	CompressorSpeed int
	ErrorCode       string
	LED             bool

	// Unconfirmed — exposed as raw values rather than guessed at.
	HeatingPriority int // "hp"; could not be exercised on the reference unit
	Reason          int // "reason"; 6 active, 3 ramping down, 8 stopped/idle

	// Raw is the untouched hp_0 equipment block.
	Raw json.RawMessage `json:"-"`
}

// GetState polls the device shadow and decodes it.
func (h *HeatPump) GetState(ctx context.Context) (*State, error) {
	shadow, err := h.GetRawShadow(ctx)
	if err != nil {
		return nil, err
	}
	return decodeState(shadow)
}

// GetRawShadow returns the full unparsed shadow, for fields not modelled here.
func (h *HeatPump) GetRawShadow(ctx context.Context) (*zodiacapi.ShadowState, error) {
	tok, err := h.session.Token(ctx)
	if err != nil {
		return nil, err
	}
	return h.zapi.GetShadowV1(ctx, tok, h.info.SerialNumber)
}

// minTemp and maxTemp bound the setpoint. The device's true limits are not
// confirmed; these reject obvious mistakes and let the device reject the rest.
const (
	minTemp = 5.0
	maxTemp = 40.0
)

// SetTargetTemperature sets the water setpoint in degrees Celsius. The device
// resolution is 0.1 °C.
//
// The unit applies a 2 °C hysteresis window around the setpoint to avoid
// short-cycling, so a write inside that window changes nothing observable.
// Confirm a write by reading TargetTemp back, not by watching Activity.
func (h *HeatPump) SetTargetTemperature(ctx context.Context, celsius float64) error {
	if celsius < minTemp || celsius > maxTemp {
		return fmt.Errorf("heatpump: setpoint %.1f°C out of range %.0f–%.0f°C", celsius, minTemp, maxTemp)
	}
	// Round rather than truncate so 24.99 does not become 24.9.
	return h.SetRaw(ctx, map[string]any{"tsp": int(celsius*10 + 0.5)})
}

// SetPower switches the unit on or off. The mode is preserved across a power
// cycle.
//
// Powering off stops the fan and compressor over roughly 90 seconds; the unit
// reports Activity ActivityOff immediately but keeps reporting a spinning-down
// compressor until then. Powering on returns ActivityIdle, then ActivityActive
// once the fan restarts. Avoid switching a running unit off and straight back
// on, which short-cycles the compressor.
func (h *HeatPump) SetPower(ctx context.Context, on bool) error {
	return h.SetRaw(ctx, map[string]any{"state": boolToInt(on)})
}

// SetMode selects Boost, Eco or Smart.
func (h *HeatPump) SetMode(ctx context.Context, m Mode) error {
	if !m.Valid() {
		return fmt.Errorf("heatpump: invalid mode %d", int(m))
	}
	return h.SetRaw(ctx, map[string]any{"st": int(m)})
}

// SetCoolingEnabled permits or forbids active cooling. When enabled and the
// water is above the target temperature, the unit cools instead of idling;
// when disabled it only ever heats. It does not by itself start a cooling
// cycle — that depends on TargetTemp being below the current water
// temperature.
func (h *HeatPump) SetCoolingEnabled(ctx context.Context, enabled bool) error {
	return h.SetRaw(ctx, map[string]any{"cl": boolToInt(enabled)})
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SetRaw writes arbitrary fields into the hp_0 desired equipment block. Use it
// to probe undocumented controls; capture the result and document it.
func (h *HeatPump) SetRaw(ctx context.Context, fields map[string]any) error {
	if len(fields) == 0 {
		return fmt.Errorf("heatpump: no fields to set")
	}
	tok, err := h.session.Token(ctx)
	if err != nil {
		return err
	}
	_, err = h.zapi.SetShadow(ctx, tok, h.info.SerialNumber, map[string]any{
		"state": map[string]any{
			"desired": map[string]any{
				"equipment": map[string]any{equipmentKey: fields},
			},
		},
	})
	return err
}

// rawState mirrors the wire format of the hp_0 equipment block.
type rawState struct {
	SN        string `json:"sn"`
	ET        string `json:"et"`
	MD        string `json:"md"`
	VR        string `json:"vr"`
	HS        string `json:"hs"`
	ErrorCode string `json:"errorCode"`
	TSP       int    `json:"tsp"`
	HP        int    `json:"hp"`
	CL        int    `json:"cl"`
	ST        int    `json:"st"`
	State     int    `json:"state"`
	Status    int    `json:"status"`
	Reason    int    `json:"reason"`
	Fan       int    `json:"fan"`
	CmprSpd   int    `json:"cmprSpd"`
	LED       int    `json:"led"`
	Sns1      sensor `json:"sns_1"`
	Sns2      sensor `json:"sns_2"`
}

type sensor struct {
	Type  string `json:"type"`
	State string `json:"state"`
	Value int    `json:"value"`
}

func decodeState(shadow *zodiacapi.ShadowState) (*State, error) {
	var stateBlock struct {
		Reported struct {
			Equipment map[string]json.RawMessage `json:"equipment"`
		} `json:"reported"`
	}
	if err := json.Unmarshal(shadow.State, &stateBlock); err != nil {
		return nil, fmt.Errorf("heatpump: decode shadow: %w", err)
	}
	blob, ok := stateBlock.Reported.Equipment[equipmentKey]
	if !ok {
		return nil, fmt.Errorf("heatpump: shadow has no %s equipment key", equipmentKey)
	}
	var raw rawState
	if err := json.Unmarshal(blob, &raw); err != nil {
		return nil, fmt.Errorf("heatpump: decode %s: %w", equipmentKey, err)
	}
	s := &State{
		SerialNumber:    raw.SN,
		Model:           raw.MD,
		EquipmentType:   raw.ET,
		FirmwareVersion: raw.VR,
		HeatingCapacity: raw.HS,
		TargetTemp:      float64(raw.TSP) / 10,
		FanRPM:          raw.Fan,
		CompressorSpeed: raw.CmprSpd,
		ErrorCode:       raw.ErrorCode,
		LED:             raw.LED != 0,
		Power:           raw.State != 0,
		Mode:            Mode(raw.ST),
		CoolingEnabled:  raw.CL != 0,
		Activity:        Activity(raw.Status),
		HeatingPriority: raw.HP,
		Reason:          raw.Reason,
		Raw:             blob,
	}
	// Match sensors by their declared type: the slot order is not guaranteed.
	for _, sn := range []sensor{raw.Sns1, raw.Sns2} {
		switch sn.Type {
		case "water":
			s.WaterTemp, s.WaterOK = float64(sn.Value)/10, sn.State == "connected"
		case "air":
			s.AirTemp, s.AirOK = float64(sn.Value)/10, sn.State == "connected"
		}
	}
	return s, nil
}

// HasError reports whether the device is signalling a fault.
// The device reports "0" (not an empty string) when healthy.
func (s *State) HasError() bool { return s.ErrorCode != "" && s.ErrorCode != "0" }
