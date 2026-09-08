package heatpump

import (
	"encoding/json"
	"testing"

	"github.com/PanterSoft/iAqualink_go/internal/zodiacapi"
)

// capturedShadow is a real response from a Z550iQ-MD4 (serial LA22120187),
// GET /devices/v1/{sn}/shadow, trimmed of the debug block.
const capturedShadow = `{
  "state": {"reported": {
    "aws": {"status": "connected"},
    "equipment": {"hp_0": {
      "errorCode": "0", "errorTime": 0, "sn": "CREC01060124220042",
      "et": "HEAT_PUMP", "md": "MD4", "vr": "13.7.0", "hs": "4 kW",
      "hp": 0, "cl": 0, "tsp": 300, "st": 0, "reason": 7,
      "fan": 0, "status": 1, "state": 1, "cmprSpd": 0,
      "sns_1": {"type": "water", "state": "connected", "value": 295},
      "sns_2": {"type": "air", "state": "connected", "value": 242},
      "led": 1
    }},
    "sn": "LA22120187", "dt": "zs500", "vr": "13.7.0"
  }},
  "deviceId": "LA22120187", "ts": 1788853555
}`

func decodeCaptured(t *testing.T) *State {
	t.Helper()
	var sh zodiacapi.ShadowState
	if err := json.Unmarshal([]byte(capturedShadow), &sh); err != nil {
		t.Fatalf("unmarshal shadow: %v", err)
	}
	st, err := decodeState(&sh)
	if err != nil {
		t.Fatalf("decodeState: %v", err)
	}
	return st
}

func TestDecodeStateFromRealDevice(t *testing.T) {
	st := decodeCaptured(t)
	// Temperatures arrive as tenths of a degree.
	if st.WaterTemp != 29.5 {
		t.Errorf("WaterTemp = %v, want 29.5", st.WaterTemp)
	}
	if st.AirTemp != 24.2 {
		t.Errorf("AirTemp = %v, want 24.2", st.AirTemp)
	}
	if st.TargetTemp != 30.0 {
		t.Errorf("TargetTemp = %v, want 30.0", st.TargetTemp)
	}
	if !st.WaterOK || !st.AirOK {
		t.Errorf("sensors should be connected: water=%t air=%t", st.WaterOK, st.AirOK)
	}
	if st.Model != "MD4" || st.EquipmentType != "HEAT_PUMP" || st.HeatingCapacity != "4 kW" {
		t.Errorf("identity = %+v", st)
	}
	if st.SerialNumber != "CREC01060124220042" {
		t.Errorf("SerialNumber = %q, want the unit's own serial", st.SerialNumber)
	}
	if !st.LED {
		t.Error("LED should be on for led=1")
	}
	// "0" means healthy — an empty-string check alone would get this wrong.
	if st.HasError() {
		t.Errorf("HasError() = true for errorCode %q, want false", st.ErrorCode)
	}
	if len(st.Raw) == 0 {
		t.Error("Raw should carry the original equipment block")
	}
	// state=1 st=0 cl=0 status=1 in the capture.
	if !st.Power {
		t.Error("Power should be true for state=1")
	}
	if st.Mode != ModeBoost {
		t.Errorf("Mode = %v, want boost for st=0", st.Mode)
	}
	if st.CoolingEnabled {
		t.Error("CoolingEnabled should be false for cl=0")
	}
	if st.Activity != ActivityIdle {
		t.Errorf("Activity = %v, want idle for status=1", st.Activity)
	}
}

// The mapping below was established by driving the unit from the iAqualink app
// and diffing the shadow; these are the observed transitions.
func TestControlFieldMapping(t *testing.T) {
	for _, c := range []struct {
		st, state, cl, status int
		mode                  Mode
		power, cooling        bool // cooling == CoolingEnabled
		activity              Activity
	}{
		{st: 0, state: 1, cl: 0, status: 2, mode: ModeBoost, power: true, activity: ActivityActive},
		{st: 1, state: 1, cl: 0, status: 1, mode: ModeEco, power: true, activity: ActivityIdle},
		{st: 2, state: 1, cl: 0, status: 2, mode: ModeSmart, power: true, activity: ActivityActive},
		{st: 1, state: 0, cl: 0, status: 0, mode: ModeEco, power: false, activity: ActivityOff},
		{st: 1, state: 1, cl: 1, status: 1, mode: ModeEco, power: true, cooling: true, activity: ActivityIdle},
	} {
		var sh zodiacapi.ShadowState
		body := `{"state":{"reported":{"equipment":{"hp_0":{` +
			`"st":` + itoa(c.st) + `,"state":` + itoa(c.state) +
			`,"cl":` + itoa(c.cl) + `,"status":` + itoa(c.status) + `}}}}}`
		if err := json.Unmarshal([]byte(body), &sh); err != nil {
			t.Fatal(err)
		}
		got, err := decodeState(&sh)
		if err != nil {
			t.Fatal(err)
		}
		if got.Mode != c.mode || got.Power != c.power || got.CoolingEnabled != c.cooling || got.Activity != c.activity {
			t.Errorf("st=%d state=%d cl=%d status=%d -> mode=%v power=%t cooling=%t activity=%v; want %v/%t/%t/%v",
				c.st, c.state, c.cl, c.status, got.Mode, got.Power, got.CoolingEnabled, got.Activity,
				c.mode, c.power, c.cooling, c.activity)
		}
	}
}

func itoa(i int) string { return string(rune('0' + i)) }

func TestModeString(t *testing.T) {
	for m, want := range map[Mode]string{ModeBoost: "boost", ModeEco: "eco", ModeSmart: "smart", Mode(9): "unknown(9)"} {
		if got := m.String(); got != want {
			t.Errorf("Mode(%d).String() = %q, want %q", int(m), got, want)
		}
	}
	if Mode(9).Valid() {
		t.Error("Mode(9) should not be valid")
	}
}

func TestSetModeRejectsInvalid(t *testing.T) {
	h := &HeatPump{}
	if err := h.SetMode(nil, Mode(7)); err == nil {
		t.Error("SetMode should reject an unknown mode before any request")
	}
}

func TestSensorsMatchedByTypeNotSlot(t *testing.T) {
	// Same data with the two sensor slots swapped: decoding must be unchanged.
	var sh zodiacapi.ShadowState
	swapped := capturedShadow
	swapped = replace(swapped, `"sns_1": {"type": "water", "state": "connected", "value": 295},`, `"sns_1": {"type": "air", "state": "connected", "value": 242},`)
	swapped = replace(swapped, `"sns_2": {"type": "air", "state": "connected", "value": 242},`, `"sns_2": {"type": "water", "state": "connected", "value": 295},`)
	if err := json.Unmarshal([]byte(swapped), &sh); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	st, err := decodeState(&sh)
	if err != nil {
		t.Fatalf("decodeState: %v", err)
	}
	if st.WaterTemp != 29.5 || st.AirTemp != 24.2 {
		t.Errorf("water=%v air=%v, want 29.5/24.2 regardless of slot order", st.WaterTemp, st.AirTemp)
	}
}

func replace(s, old, new string) string {
	i := index(s, old)
	if i < 0 {
		return s
	}
	return s[:i] + new + s[i+len(old):]
}

func index(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestHasError(t *testing.T) {
	for code, want := range map[string]bool{"0": false, "": false, "4": true, "17": true} {
		s := &State{ErrorCode: code}
		if got := s.HasError(); got != want {
			t.Errorf("HasError(%q) = %t, want %t", code, got, want)
		}
	}
}

func TestDecodeStateMissingEquipment(t *testing.T) {
	var sh zodiacapi.ShadowState
	json.Unmarshal([]byte(`{"state":{"reported":{"equipment":{"robot.1":{}}}}}`), &sh)
	if _, err := decodeState(&sh); err == nil {
		t.Error("want an error when hp_0 is absent")
	}
}

func TestSetTargetTemperatureRejectsOutOfRange(t *testing.T) {
	h := &HeatPump{}
	for _, c := range []float64{-1, 0, 4.9, 40.1, 100} {
		if err := h.SetTargetTemperature(nil, c); err == nil {
			t.Errorf("SetTargetTemperature(%v) should be rejected before any request", c)
		}
	}
}
