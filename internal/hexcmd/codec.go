// Package hexcmd encodes and decodes the binary-over-hex protocol used by
// i2d_robot devices (Polaris IQ series). Commands are sent as hex strings and
// responses arrive as plain-text hex strings with no spaces (e.g. "001104000B73…").
//
// Protocol summary:
//
//	Command format:  0A <cmd> [<subcmd>]
//	Response format: 00 <cmd> <payload>
package hexcmd

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// --- Command constants (sent as the "request" param) ---

const (
	// CommandGetSchedule returns the weekly cleaning schedule.
	CommandGetSchedule = "0A0D"
	// CommandGetStatus returns the current device status.
	CommandGetStatus = "0A11"

	// CommandStop clears errors and stops the robot.
	CommandStop = "0A1210"
	// CommandStart starts a cleaning cycle.
	CommandStart = "0A1240"

	// CommandSubtract30 subtracts 30 minutes from the current cleaning session.
	CommandSubtract30 = "0A1300"
	// CommandAdd30 adds 30 minutes to the current cleaning session.
	CommandAdd30 = "0A1301"

	// CommandLiftStop stops the lift system.
	CommandLiftStop = "0A1700"
	// CommandLiftUp activates the lift system.
	CommandLiftUp = "0A1701"

	// Remote-control directions.
	CommandMoveBackward = "0A1B42" // 'B'
	CommandMoveForward  = "0A1B46" // 'F'
	CommandMoveLeft     = "0A1B4C" // 'L'
	CommandMoveRight    = "0A1B52" // 'R'
)

// CommandParams builds the "params" query string for execute_read_command.
// timeout is in milliseconds; the iAqualink app uses 800 by default.
func CommandParams(request string, timeoutMs int) string {
	if timeoutMs <= 0 {
		timeoutMs = 800
	}
	return fmt.Sprintf("request=%s&timeout=%d", request, timeoutMs)
}

// --- Response codes ---

const (
	ResponseCodeSchedule = 0x0D
	ResponseCodeStatus   = 0x11
	ResponseCodeAck      = 0x01
)

// ResponseOpcode returns the opcode byte from a raw hex response string.
func ResponseOpcode(raw string) (byte, error) {
	b, err := decodeHex(raw)
	if err != nil {
		return 0, err
	}
	if len(b) < 2 {
		return 0, fmt.Errorf("hexcmd: response too short (%d bytes)", len(b))
	}
	return b[1], nil
}

// --- Schedule ---

// DaySchedule represents the cleaning schedule for one day of the week.
type DaySchedule struct {
	Hour   int
	Minute int
}

// Disabled returns true if this day has no scheduled cleaning.
// A zeroed-out entry (0:00) is typically used to indicate disabled.
func (d DaySchedule) Disabled() bool {
	return d.Hour == 0 && d.Minute == 0
}

// WeeklySchedule holds per-day schedules, Monday=0 … Sunday=6.
type WeeklySchedule struct {
	Days [7]DaySchedule
}

// DayNames maps index 0–6 to day names (Monday-first).
var DayNames = [7]string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

// DecodeSchedule parses a schedule response hex string.
//
// Wire format (stripped of leading "000D7F"):
//
//	For each day (Monday..Sunday): [hour: 1 byte][minute: 1 byte]
func DecodeSchedule(raw string) (*WeeklySchedule, error) {
	b, err := decodeHex(raw)
	if err != nil {
		return nil, err
	}
	// Expected: 00 0D ?? [HH MM] x7  →  3 header bytes + 14 day bytes = 17
	if len(b) < 17 {
		return nil, fmt.Errorf("hexcmd: schedule response too short (%d bytes)", len(b))
	}
	var ws WeeklySchedule
	offset := 3 // skip 00 0D ??
	for i := 0; i < 7; i++ {
		ws.Days[i] = DaySchedule{Hour: int(b[offset]), Minute: int(b[offset+1])}
		offset += 2
	}
	return &ws, nil
}

// --- Status ---

// State represents the robot's operational state.
type State byte

const (
	StateStopped      State = 0x01
	StateRunning      State = 0x02
	StateFinished     State = 0x03
	StateRunning2     State = 0x04 // same as Running; seen 10 min in
	StateLiftSystem   State = 0x0A
	StateRemoteCtrl   State = 0x0B
	StateFinishing    State = 0x0C
	StateErrorInitial State = 0x0D // error in first 10 minutes
	StateErrorPersist State = 0x0E // error after 10 minutes
)

func (s State) String() string {
	switch s {
	case StateStopped:
		return "stopped"
	case StateRunning, StateRunning2:
		return "running"
	case StateFinished:
		return "finished"
	case StateLiftSystem:
		return "lift_system"
	case StateRemoteCtrl:
		return "remote_control"
	case StateFinishing:
		return "finishing"
	case StateErrorInitial, StateErrorPersist:
		return "error"
	default:
		return fmt.Sprintf("unknown(0x%02X)", byte(s))
	}
}

// ErrorCode represents a device fault.
type ErrorCode byte

const (
	ErrorNone                 ErrorCode = 0x00
	ErrorPumpMotor            ErrorCode = 0x04
	ErrorDriveMotorRight      ErrorCode = 0x05
	ErrorOutOfWater           ErrorCode = 0x08
	ErrorCommunication        ErrorCode = 0x0A
)

func (e ErrorCode) String() string {
	switch e {
	case ErrorNone:
		return "none"
	case ErrorPumpMotor:
		return "pump_motor_consumption"
	case ErrorDriveMotorRight:
		return "drive_motor_right_consumption"
	case ErrorOutOfWater:
		return "out_of_water"
	case ErrorCommunication:
		return "communication"
	default:
		return fmt.Sprintf("unknown(0x%02X)", byte(e))
	}
}

// CleaningMode encodes the cleaning pattern and intensity.
type CleaningMode byte

const (
	CleaningModeFloorStandard        CleaningMode = 0x08
	CleaningModeFloorHigh            CleaningMode = 0x09
	CleaningModeFloorWallsStandard   CleaningMode = 0x0A
	CleaningModeFloorWallsHigh       CleaningMode = 0x0B
	CleaningModeWaterlineStandard    CleaningMode = 0x0C
	CleaningModeWaterlineHigh        CleaningMode = 0x0D
)

func (m CleaningMode) String() string {
	switch m {
	case CleaningModeFloorStandard:
		return "floor/standard"
	case CleaningModeFloorHigh:
		return "floor/high"
	case CleaningModeFloorWallsStandard:
		return "floor+walls/standard"
	case CleaningModeFloorWallsHigh:
		return "floor+walls/high"
	case CleaningModeWaterlineStandard:
		return "waterline/standard"
	case CleaningModeWaterlineHigh:
		return "waterline/high"
	default:
		return fmt.Sprintf("unknown(0x%02X)", byte(m))
	}
}

// Status is the decoded device status.
type Status struct {
	State           State
	Error           ErrorCode
	CleaningMode    CleaningMode
	CanisterFull    bool
	MinutesLeft     int
	UptimeMinutes   uint32
	RuntimeMinutes  uint32
}

// DecodeStatus parses a status response hex string.
//
// Wire format:
//
//	00 11 <state> <error> <mode> <minutesLeft> [uptime: 3LE] [runtime: 3LE] ...
func DecodeStatus(raw string) (*Status, error) {
	b, err := decodeHex(raw)
	if err != nil {
		return nil, err
	}
	// Minimum: 00 11 + 4 meaningful bytes + 6 timing bytes = 12
	if len(b) < 12 {
		return nil, fmt.Errorf("hexcmd: status response too short (%d bytes)", len(b))
	}
	// b[0]=00, b[1]=11
	s := &Status{
		State:        State(b[2]),
		Error:        ErrorCode(b[3]),
		CleaningMode: CleaningMode(b[4] & 0x0F),
		CanisterFull: (b[4] & 0x10) != 0,
		MinutesLeft:  int(b[5]),
	}
	if len(b) >= 9 {
		s.UptimeMinutes = uint32(b[6]) | uint32(b[7])<<8 | uint32(b[8])<<16
	}
	if len(b) >= 12 {
		s.RuntimeMinutes = uint32(b[9]) | uint32(b[10])<<8 | uint32(b[11])<<16
	}
	return s, nil
}

// --- helpers ---

func decodeHex(s string) ([]byte, error) {
	s = strings.ReplaceAll(s, " ", "")
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("hexcmd: invalid hex %q: %w", s, err)
	}
	return b, nil
}
