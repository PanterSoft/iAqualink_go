package hexcmd

import (
	"testing"
)

// Real captured hex strings from a Zodiac Voyager RE 4400 iQ (cyclonext).
// Source: tekkamanendless/iaqualink README (community capture).

func TestDecodeStatus_Running(t *testing.T) {
	// 0011 04 00 0B 73 09C305 B3FD01 1F4309 0F4570
	raw := "001104000B7309C305B3FD011F43090F4570"
	s, err := DecodeStatus(raw)
	if err != nil {
		t.Fatalf("DecodeStatus error: %v", err)
	}
	if s.State != StateRunning2 {
		t.Errorf("State = %v, want %v", s.State, StateRunning2)
	}
	if s.Error != ErrorNone {
		t.Errorf("Error = %v, want %v", s.Error, ErrorNone)
	}
	if s.CleaningMode != CleaningModeFloorWallsHigh {
		t.Errorf("CleaningMode = %v, want %v", s.CleaningMode, CleaningModeFloorWallsHigh)
	}
	if s.MinutesLeft != 0x73 {
		t.Errorf("MinutesLeft = %d, want %d", s.MinutesLeft, 0x73)
	}
	if s.CanisterFull {
		t.Errorf("CanisterFull = true, want false")
	}
}

func TestDecodeStatus_Finished(t *testing.T) {
	// 0011 03 00 0B D2 3BCF05 4E0602 1F4309 0F4570
	raw := "001103000BD23BCF054E06021F43090F4570"
	s, err := DecodeStatus(raw)
	if err != nil {
		t.Fatalf("DecodeStatus error: %v", err)
	}
	if s.State != StateFinished {
		t.Errorf("State = %v, want %v", s.State, StateFinished)
	}
}

func TestDecodeStatus_ErrorOutOfWater(t *testing.T) {
	// 0011 0D 08 0B D2 B3D105 180702 1F4309 0F4570
	raw := "00110D080BD2B3D1051807021F43090F4570"
	s, err := DecodeStatus(raw)
	if err != nil {
		t.Fatalf("DecodeStatus error: %v", err)
	}
	if s.State != StateErrorInitial {
		t.Errorf("State = %v, want %v", s.State, StateErrorInitial)
	}
	if s.Error != ErrorOutOfWater {
		t.Errorf("Error = %v, want %v", s.Error, ErrorOutOfWater)
	}
}

func TestDecodeStatus_CleaningModes(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		mode CleaningMode
	}{
		{"floor+walls/high", "001104000B84AFC605 6F00021F43090F4570", CleaningModeFloorWallsHigh},
		{"floor/standard", "001102000863B1C6056F00021F43090F4570", CleaningModeFloorStandard},
		{"waterline/standard", "001102000C36B2C6056F00021F43090F4570", CleaningModeWaterlineStandard},
		{"floor/high custom", "001102000963B3C6056F00021F43090F4570", CleaningModeFloorHigh},
		{"floor+walls/standard custom", "001102000A9FB4C6056F00021F4309000000", CleaningModeFloorWallsStandard},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := DecodeStatus(tt.raw)
			if err != nil {
				t.Fatalf("DecodeStatus error: %v", err)
			}
			if s.CleaningMode != tt.mode {
				t.Errorf("CleaningMode = %v, want %v", s.CleaningMode, tt.mode)
			}
		})
	}
}

func TestDecodeStatus_TooShort(t *testing.T) {
	_, err := DecodeStatus("0011")
	if err == nil {
		t.Fatal("expected error for short input, got nil")
	}
}

func TestDecodeStatus_InvalidHex(t *testing.T) {
	_, err := DecodeStatus("ZZZZ")
	if err == nil {
		t.Fatal("expected error for invalid hex, got nil")
	}
}

func TestDecodeSchedule_EveryDayAt3AM(t *testing.T) {
	// Every day at 3am: 000D 7F 0300 0300 0300 0300 0300 0300 0300
	raw := "000D7F03000300030003000300030003000300"
	sched, err := DecodeSchedule(raw)
	if err != nil {
		t.Fatalf("DecodeSchedule error: %v", err)
	}
	for i, day := range sched.Days {
		if day.Hour != 3 || day.Minute != 0 {
			t.Errorf("Day %s: got %02d:%02d, want 03:00", DayNames[i], day.Hour, day.Minute)
		}
	}
}

func TestDecodeSchedule_TooShort(t *testing.T) {
	_, err := DecodeSchedule("000D")
	if err == nil {
		t.Fatal("expected error for short input, got nil")
	}
}

func TestCommandParams(t *testing.T) {
	got := CommandParams(CommandStart, 800)
	want := "request=0A1240&timeout=800"
	if got != want {
		t.Errorf("CommandParams = %q, want %q", got, want)
	}
}

func TestCommandParams_DefaultTimeout(t *testing.T) {
	got := CommandParams(CommandStart, 0)
	want := "request=0A1240&timeout=800"
	if got != want {
		t.Errorf("CommandParams (zero timeout) = %q, want %q", got, want)
	}
}

func TestResponseOpcode(t *testing.T) {
	op, err := ResponseOpcode("001104000B73")
	if err != nil {
		t.Fatalf("ResponseOpcode error: %v", err)
	}
	if op != ResponseCodeStatus {
		t.Errorf("opcode = 0x%02X, want 0x%02X", op, ResponseCodeStatus)
	}
}

func TestStateString(t *testing.T) {
	tests := []struct {
		state State
		want  string
	}{
		{StateStopped, "stopped"},
		{StateRunning, "running"},
		{StateRunning2, "running"},
		{StateFinished, "finished"},
		{StateLiftSystem, "lift_system"},
		{StateRemoteCtrl, "remote_control"},
		{StateFinishing, "finishing"},
		{StateErrorInitial, "error"},
		{StateErrorPersist, "error"},
	}
	for _, tt := range tests {
		if got := tt.state.String(); got != tt.want {
			t.Errorf("State(0x%02X).String() = %q, want %q", byte(tt.state), got, tt.want)
		}
	}
}

func TestDayScheduleDisabled(t *testing.T) {
	if !(DaySchedule{0, 0}).Disabled() {
		t.Error("DaySchedule{0,0} should be disabled")
	}
	if (DaySchedule{3, 0}).Disabled() {
		t.Error("DaySchedule{3,0} should not be disabled")
	}
}
