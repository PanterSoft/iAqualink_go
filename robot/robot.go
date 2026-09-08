// Package robot provides high-level control for iAqualink robot pool cleaners.
//
// Two device families are supported:
//   - I2DRobot  (DeviceType "i2d_robot")  — Polaris IQ series. Uses the legacy
//     iAqualink REST API with a binary-over-hex command protocol.
//   - CycloneXT (DeviceType "cyclonext")  — Zodiac Voyager series. Uses the
//     Zodiac REST + WebSocket API with JSON shadow state.
//
// Use Open to construct the right type from any DeviceInfo:
//
//	r, err := robot.Open(info, session)
package robot

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	iaqualink "github.com/PanterSoft/iAqualink_go"
	"github.com/PanterSoft/iAqualink_go/internal/hexcmd"
	"github.com/PanterSoft/iAqualink_go/internal/iarapi"
	"github.com/PanterSoft/iAqualink_go/internal/ws"
	"github.com/PanterSoft/iAqualink_go/internal/zodiacapi"
)

// Robot is the common interface for all robot cleaner device types.
type Robot interface {
	iaqualink.Device
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

// Open returns the correct Robot implementation for info.DeviceType.
// Returns ErrUnsupportedDevice if the device type is not a known robot.
func Open(info iaqualink.DeviceInfo, s *iaqualink.Session) (Robot, error) {
	switch info.DeviceType {
	case iaqualink.DeviceTypeI2DRobot:
		return NewI2DRobot(info, s)
	case iaqualink.DeviceTypeCycloneXT:
		return NewCycloneXT(info, s)
	default:
		return nil, fmt.Errorf("%w: %q", iaqualink.ErrUnsupportedDevice, info.DeviceType)
	}
}

// Direction is a remote-control movement direction.
type Direction int

const (
	DirectionForward  Direction = iota
	DirectionBackward Direction = iota
	DirectionLeft     Direction = iota
	DirectionRight    Direction = iota
)

func (d Direction) command() string {
	switch d {
	case DirectionForward:
		return hexcmd.CommandMoveForward
	case DirectionBackward:
		return hexcmd.CommandMoveBackward
	case DirectionLeft:
		return hexcmd.CommandMoveLeft
	case DirectionRight:
		return hexcmd.CommandMoveRight
	}
	return ""
}

// --- I2DRobot (Polaris IQ series) ---

// I2DRobot controls Polaris IQ robot cleaners via the legacy hex command API.
type I2DRobot struct {
	info       iaqualink.DeviceInfo
	session    *iaqualink.Session
	api        *iarapi.Client
	cmdTimeout int // milliseconds
}

// NewI2DRobot wraps a DeviceInfo for I2D robot control.
// Returns ErrUnsupportedDevice if info.DeviceType is not "i2d_robot".
func NewI2DRobot(info iaqualink.DeviceInfo, s *iaqualink.Session) (*I2DRobot, error) {
	if info.DeviceType != iaqualink.DeviceTypeI2DRobot {
		return nil, fmt.Errorf("%w: %q", iaqualink.ErrUnsupportedDevice, info.DeviceType)
	}
	if s == nil {
		return nil, iaqualink.ErrNotAuthenticated
	}
	return &I2DRobot{info: info, session: s, api: iarapi.New(), cmdTimeout: 800}, nil
}

func (r *I2DRobot) Info() iaqualink.DeviceInfo { return r.info }

// WithTimeout returns a copy of r that uses the given command timeout in
// milliseconds. The default is 800 ms (matching the iAqualink app).
func (r *I2DRobot) WithTimeout(ms int) *I2DRobot {
	c := *r
	c.cmdTimeout = ms
	return &c
}

// GetStatus polls the device for its current status.
func (r *I2DRobot) GetStatus(ctx context.Context) (*hexcmd.Status, error) {
	resp, err := r.exec(ctx, hexcmd.CommandGetStatus)
	if err != nil {
		return nil, err
	}
	return hexcmd.DecodeStatus(resp.Command.Response)
}

// GetSchedule polls the device for its weekly cleaning schedule.
func (r *I2DRobot) GetSchedule(ctx context.Context) (*hexcmd.WeeklySchedule, error) {
	resp, err := r.exec(ctx, hexcmd.CommandGetSchedule)
	if err != nil {
		return nil, err
	}
	return hexcmd.DecodeSchedule(resp.Command.Response)
}

func (r *I2DRobot) Start(ctx context.Context) error {
	_, err := r.exec(ctx, hexcmd.CommandStart)
	return err
}

func (r *I2DRobot) Stop(ctx context.Context) error {
	_, err := r.exec(ctx, hexcmd.CommandStop)
	return err
}

func (r *I2DRobot) AddTime(ctx context.Context) error {
	_, err := r.exec(ctx, hexcmd.CommandAdd30)
	return err
}

func (r *I2DRobot) SubtractTime(ctx context.Context) error {
	_, err := r.exec(ctx, hexcmd.CommandSubtract30)
	return err
}

// LiftUp activates the lift system to retrieve the robot from the pool.
func (r *I2DRobot) LiftUp(ctx context.Context) error {
	_, err := r.exec(ctx, hexcmd.CommandLiftUp)
	return err
}

// LiftStop stops the lift system.
func (r *I2DRobot) LiftStop(ctx context.Context) error {
	_, err := r.exec(ctx, hexcmd.CommandLiftStop)
	return err
}

// Move sends a directional remote-control command.
func (r *I2DRobot) Move(ctx context.Context, dir Direction) error {
	cmd := dir.command()
	if cmd == "" {
		return fmt.Errorf("robot: unknown direction %v", dir)
	}
	_, err := r.exec(ctx, cmd)
	return err
}

func (r *I2DRobot) exec(ctx context.Context, command string) (*iarapi.CommandResponse, error) {
	params := hexcmd.CommandParams(command, r.cmdTimeout)
	return r.api.ExecuteCommand(ctx,
		r.info.SerialNumber, r.session.UserID, r.session.AuthenticationToken,
		command, params)
}

// --- CycloneXT (Zodiac Voyager series) ---

// CycloneXT controls Zodiac Voyager robots via the Zodiac WebSocket + REST APIs.
// Shadow state uses the equipment key "robot.1".
type CycloneXT struct {
	info    iaqualink.DeviceInfo
	session *iaqualink.Session
	zapi    *zodiacapi.Client
}

// NewCycloneXT wraps a DeviceInfo for CycloneXT robot control.
// Returns ErrUnsupportedDevice if info.DeviceType is not "cyclonext".
func NewCycloneXT(info iaqualink.DeviceInfo, s *iaqualink.Session) (*CycloneXT, error) {
	if info.DeviceType != iaqualink.DeviceTypeCycloneXT {
		return nil, fmt.Errorf("%w: %q", iaqualink.ErrUnsupportedDevice, info.DeviceType)
	}
	if s == nil {
		return nil, iaqualink.ErrNotAuthenticated
	}
	return &CycloneXT{info: info, session: s, zapi: zodiacapi.New()}, nil
}

func (r *CycloneXT) Info() iaqualink.DeviceInfo { return r.info }

// CycloneState is the decoded equipment state for the "robot.1" key in the
// Zodiac device shadow. Fields match what the app displays.
type CycloneState struct {
	Mode         int            `json:"mode"`       // 0=idle, 1=running
	Direction    int            `json:"direction"`  // undocumented
	Cycle        int            `json:"cycle"`      // cleaning program index
	CycleStart   time.Time      `json:"-"`          // decoded from cycleStartTime (unix)
	CanisterFull bool           `json:"-"`          // decoded from canister field
	TotalRuntime int            `json:"totRunTime"` // total runtime in minutes
	FirmwareVer  string         `json:"vr"`
	EquipmentID  string         `json:"equipmentId"`
	Errors       CycloneErrors  `json:"errors"`
	Durations    map[string]int `json:"durations"`
}

// CycloneErrors holds the last error reported by the device.
type CycloneErrors struct {
	Timestamp time.Time `json:"-"` // decoded from unix seconds
	Code      int       `json:"code"`
}

type rawCycloneState struct {
	Mode           int    `json:"mode"`
	Direction      int    `json:"direction"`
	Cycle          int    `json:"cycle"`
	CycleStartTime int64  `json:"cycleStartTime"`
	Canister       int    `json:"canister"`
	TotRunTime     int    `json:"totRunTime"`
	Vr             string `json:"vr"`
	EquipmentID    string `json:"equipmentId"`
	Errors         struct {
		Timestamp int64 `json:"timestamp"`
		Code      int   `json:"code"`
	} `json:"errors"`
	Durations map[string]int `json:"durations"`
}

// GetState returns the current decoded state of the robot.
func (r *CycloneXT) GetState(ctx context.Context) (*CycloneState, error) {
	tok, err := r.session.Token(ctx)
	if err != nil {
		return nil, err
	}
	shadow, err := r.zapi.GetShadow(ctx, tok, r.info.SerialNumber)
	if err != nil {
		return nil, err
	}
	return decodeCycloneState(shadow)
}

// GetRawShadow returns the full unparsed shadow for debugging or accessing
// fields not yet covered by the typed API.
func (r *CycloneXT) GetRawShadow(ctx context.Context) (*zodiacapi.ShadowState, error) {
	tok, err := r.session.Token(ctx)
	if err != nil {
		return nil, err
	}
	return r.zapi.GetShadow(ctx, tok, r.info.SerialNumber)
}

// GetFeatures lists the feature flags supported by this device.
func (r *CycloneXT) GetFeatures(ctx context.Context) ([]string, error) {
	tok, err := r.session.Token(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := r.zapi.GetFeatures(ctx, tok, r.info.SerialNumber)
	if err != nil {
		return nil, err
	}
	return resp.Features, nil
}

// Start sets mode=1 on robot.1 (begin cleaning).
func (r *CycloneXT) Start(ctx context.Context) error {
	return r.setEquipment(ctx, map[string]any{"mode": 1})
}

// Stop sets mode=0 on robot.1 (stop cleaning).
func (r *CycloneXT) Stop(ctx context.Context) error {
	return r.setEquipment(ctx, map[string]any{"mode": 0})
}

func (r *CycloneXT) setEquipment(ctx context.Context, fields map[string]any) error {
	desired := map[string]any{
		"equipment": map[string]any{"robot.1": fields},
	}
	tok, err := r.session.Token(ctx)
	if err != nil {
		return err
	}
	_, err = r.zapi.SetShadow(ctx, tok, r.info.SerialNumber, map[string]any{
		"state": map[string]any{"desired": desired},
	})
	return err
}

// Subscribe opens a WebSocket connection and streams state events to fn.
// Blocks until ctx is cancelled or fn returns an error.
func (r *CycloneXT) Subscribe(ctx context.Context, fn func(*ws.Envelope) error) error {
	tok, err := r.session.Token(ctx)
	if err != nil {
		return err
	}
	wsc := &ws.Client{}
	if err := wsc.Connect(ctx, tok); err != nil {
		return fmt.Errorf("robot: subscribe: %w", err)
	}
	defer wsc.Close()
	if err := wsc.Subscribe(ctx, r.session.UserID, r.info.SerialNumber); err != nil {
		return fmt.Errorf("robot: subscribe: %w", err)
	}
	return wsc.ReadLoop(ctx, fn)
}

// decodeCycloneState extracts the "robot.1" equipment block from a shadow response.
func decodeCycloneState(shadow *zodiacapi.ShadowState) (*CycloneState, error) {
	// Navigate state.reported.equipment["robot.1"]
	var reported struct {
		Equipment map[string]json.RawMessage `json:"equipment"`
	}
	var stateBlock struct {
		Reported json.RawMessage `json:"reported"`
	}
	if err := json.Unmarshal(shadow.State, &stateBlock); err != nil {
		return nil, fmt.Errorf("robot: decode shadow state: %w", err)
	}
	if err := json.Unmarshal(stateBlock.Reported, &reported); err != nil {
		return nil, fmt.Errorf("robot: decode shadow reported: %w", err)
	}
	robotRaw, ok := reported.Equipment["robot.1"]
	if !ok {
		return nil, fmt.Errorf("robot: shadow has no robot.1 equipment key")
	}
	var raw rawCycloneState
	if err := json.Unmarshal(robotRaw, &raw); err != nil {
		return nil, fmt.Errorf("robot: decode robot.1 state: %w", err)
	}
	return &CycloneState{
		Mode:         raw.Mode,
		Direction:    raw.Direction,
		Cycle:        raw.Cycle,
		CycleStart:   time.Unix(raw.CycleStartTime, 0),
		CanisterFull: raw.Canister != 0,
		TotalRuntime: raw.TotRunTime,
		FirmwareVer:  raw.Vr,
		EquipmentID:  raw.EquipmentID,
		Errors: CycloneErrors{
			Timestamp: time.Unix(raw.Errors.Timestamp, 0),
			Code:      raw.Errors.Code,
		},
		Durations: raw.Durations,
	}, nil
}
