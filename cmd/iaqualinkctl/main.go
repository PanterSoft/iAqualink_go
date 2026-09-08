// Command iaqualinkctl exercises the library end to end: log in, discover
// devices, read state and send control commands.
//
//	iaqualinkctl login              # IAQUALINK_EMAIL / IAQUALINK_PASSWORD, or -email/-password
//	iaqualinkctl devices
//	iaqualinkctl status  <serial>
//	iaqualinkctl set-temp <serial> <celsius>       # zs500 heat pumps
//	iaqualinkctl mode    <serial> eco|smart|boost
//	iaqualinkctl cooling <serial> on|off           # allow active cooling
//	iaqualinkctl on|off  <serial>
//	iaqualinkctl start   <serial>
//	iaqualinkctl stop    <serial>
//	iaqualinkctl shadow  <serial>   # raw shadow JSON (reverse engineering)
//	iaqualinkctl diff    <serial> [seconds]  # poll and print only what changes
//	iaqualinkctl features <serial>
//	iaqualinkctl watch   <serial>   # stream WebSocket events
//	iaqualinkctl raw     <serial> <command> [params]
//
// Credentials come from IAQUALINK_EMAIL / IAQUALINK_PASSWORD, which are read
// from a .env file in the working directory when present. The session is
// cached in ~/.config/iaqualink/session.json, so login is only needed once.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	iaqualink "github.com/PanterSoft/iAqualink_go"
	"github.com/PanterSoft/iAqualink_go/heatpump"
	"github.com/PanterSoft/iAqualink_go/internal/hexcmd"
	"github.com/PanterSoft/iAqualink_go/internal/iarapi"
	"github.com/PanterSoft/iAqualink_go/internal/ws"
	"github.com/PanterSoft/iAqualink_go/internal/zodiacapi"
	"github.com/PanterSoft/iAqualink_go/robot"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	args := os.Args[1:]
	if len(args) == 0 {
		return fmt.Errorf("usage: iaqualinkctl <login|devices|status|set-temp|mode|cooling|on|off|shadow|diff|features|watch|raw> [args]")
	}
	cmd, args := args[0], args[1:]

	if cmd == "login" {
		if err := loadDotEnv(".env"); err != nil {
			return err
		}
		return login(ctx, args)
	}

	s, err := loadSession()
	if err != nil {
		return err
	}

	switch cmd {
	case "devices":
		return listDevices(ctx, s)
	case "status", "start", "stop", "shadow", "diff", "features", "watch", "raw",
		"set-temp", "mode", "cooling", "on", "off":
		if len(args) == 0 {
			return fmt.Errorf("%s: need a device serial (see `iaqualinkctl devices`)", cmd)
		}
		info, err := findDevice(ctx, s, args[0])
		if err != nil {
			return err
		}
		return deviceCmd(ctx, s, info, cmd, args[1:])
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

// --- session persistence ---

func sessionPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "iaqualink", "session.json"), nil
}

func login(ctx context.Context, args []string) error {
	email, password := os.Getenv("IAQUALINK_EMAIL"), os.Getenv("IAQUALINK_PASSWORD")
	for i := 0; i+1 < len(args); i += 2 {
		switch args[i] {
		case "-email":
			email = args[i+1]
		case "-password":
			password = args[i+1]
		}
	}
	if email == "" || password == "" {
		return fmt.Errorf("set IAQUALINK_EMAIL and IAQUALINK_PASSWORD in .env (copy .env.example), the environment, or -email/-password")
	}
	c, err := iaqualink.NewClient(ctx, email, password)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(c.Session(), "", "  ")
	if err != nil {
		return err
	}
	path, err := sessionPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// 0600: the file holds a long-lived refresh token.
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	fmt.Printf("logged in as %s (user_id %s); session saved to %s\n", c.Session().Email, c.Session().UserID, path)
	return nil
}

// loadDotEnv reads KEY=VALUE lines from path into the environment. A missing
// file is not an error, and real environment variables always win.
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("%s:%d: expected KEY=VALUE, got %q", path, n, line)
		}
		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if key == "" {
			return fmt.Errorf("%s:%d: empty key", path, n)
		}
		if _, set := os.LookupEnv(key); !set {
			if err := os.Setenv(key, val); err != nil {
				return err
			}
		}
	}
	return sc.Err()
}

func loadSession() (*iaqualink.Session, error) {
	path, err := sessionPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("no saved session (%v) — run `iaqualinkctl login` first", err)
	}
	return iaqualink.SessionFromJSON(data)
}

// --- commands ---

func listDevices(ctx context.Context, s *iaqualink.Session) error {
	devices, err := iaqualink.ListDevices(ctx, s)
	if err != nil {
		return err
	}
	if len(devices) == 0 {
		fmt.Println("no devices registered to this account")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SERIAL\tTYPE\tNAME\tFIRMWARE\tLAST ACTIVITY")
	for _, d := range devices {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n",
			d.SerialNumber, d.DeviceType, d.Name, deref(d.FirmwareVersion), timeOrDash(d))
	}
	return w.Flush()
}

func findDevice(ctx context.Context, s *iaqualink.Session, serial string) (iaqualink.DeviceInfo, error) {
	devices, err := iaqualink.ListDevices(ctx, s)
	if err != nil {
		return iaqualink.DeviceInfo{}, err
	}
	for _, d := range devices {
		if d.SerialNumber == serial || d.Name == serial {
			return d, nil
		}
	}
	return iaqualink.DeviceInfo{}, fmt.Errorf("no device with serial or name %q", serial)
}

func deviceCmd(ctx context.Context, s *iaqualink.Session, info iaqualink.DeviceInfo, cmd string, args []string) error {
	switch cmd {
	case "shadow":
		sh, err := readShadow(ctx, s, info)
		if err != nil {
			return err
		}
		return dump(sh)

	case "diff":
		secs := 300
		if len(args) > 0 {
			if n, err := strconv.Atoi(args[0]); err == nil {
				secs = n
			}
		}
		return diffLoop(ctx, s, info, secs)

	case "features":
		tok, err := s.Token(ctx)
		if err != nil {
			return err
		}
		f, err := zodiacapi.New().GetFeatures(ctx, tok, info.SerialNumber)
		if err != nil {
			return err
		}
		return dump(f)

	case "raw":
		if len(args) == 0 {
			return fmt.Errorf("raw: need a command (e.g. 0A11)")
		}
		params := hexcmd.CommandParams(args[0], 800)
		if len(args) > 1 {
			params = args[1]
		}
		resp, err := iarapi.New().ExecuteCommand(ctx,
			info.SerialNumber, s.UserID, s.AuthenticationToken, args[0], params)
		if err != nil {
			return err
		}
		return dump(resp)

	case "watch":
		// Subscribing is device-type agnostic, so this works for device types
		// the typed robot API does not cover.
		tok, err := s.Token(ctx)
		if err != nil {
			return err
		}
		wsc := &ws.Client{}
		if err := wsc.Connect(ctx, tok); err != nil {
			return err
		}
		defer wsc.Close()
		if err := wsc.Subscribe(ctx, s.UserID, info.SerialNumber); err != nil {
			return err
		}
		return wsc.ReadLoop(ctx, func(e *ws.Envelope) error { return dump(e) })
	}

	if info.DeviceType == iaqualink.DeviceTypeZS500 {
		return heatPumpCmd(ctx, s, info, cmd, args)
	}

	// status / start / stop go through the typed robot API.
	r, err := robot.Open(info, s)
	if err != nil {
		return err
	}
	switch cmd {
	case "start":
		return r.Start(ctx)
	case "stop":
		return r.Stop(ctx)
	case "status":
		switch t := r.(type) {
		case *robot.I2DRobot:
			st, err := t.GetStatus(ctx)
			if err != nil {
				return err
			}
			fmt.Printf("state=%s error=%s mode=%s canister_full=%t minutes_left=%d uptime=%dm runtime=%dm\n",
				st.State, st.Error, st.CleaningMode, st.CanisterFull, st.MinutesLeft, st.UptimeMinutes, st.RuntimeMinutes)
			return nil
		case *robot.CycloneXT:
			st, err := t.GetState(ctx)
			if err != nil {
				return err
			}
			return dump(st)
		}
	}
	return fmt.Errorf("%s: not supported for device type %q", cmd, info.DeviceType)
}

// readShadow fetches the device shadow from whichever route the device type
// is served on: zs500 rejects v2 with "missing signature", robots need v2.
func readShadow(ctx context.Context, s *iaqualink.Session, info iaqualink.DeviceInfo) (*zodiacapi.ShadowState, error) {
	tok, err := s.Token(ctx)
	if err != nil {
		return nil, err
	}
	c := zodiacapi.New()
	if info.DeviceType == iaqualink.DeviceTypeZS500 {
		return c.GetShadowV1(ctx, tok, info.SerialNumber)
	}
	return c.GetShadow(ctx, tok, info.SerialNumber)
}

// diffLoop polls the shadow and prints only fields whose value changed, so an
// action performed in the app shows up as an isolated set of lines.
func diffLoop(ctx context.Context, s *iaqualink.Session, info iaqualink.DeviceInfo, seconds int) error {
	deadline := time.Now().Add(time.Duration(seconds) * time.Second)
	prev := map[string]string{}
	first := true
	// The API returns 429 below roughly one request per 10s.
	const interval = 10 * time.Second
	wait := interval
	for time.Now().Before(deadline) {
		sh, err := readShadow(ctx, s, info)
		if err != nil {
			fmt.Printf("%s  poll error: %v\n", time.Now().Format("15:04:05"), err)
			// Back off on rate limiting rather than hammering through it.
			if wait < 60*time.Second {
				wait *= 2
			}
		} else {
			wait = interval
			cur := map[string]string{}
			var reported struct {
				Reported json.RawMessage `json:"reported"`
			}
			if err := json.Unmarshal(sh.State, &reported); err != nil {
				return err
			}
			var v any
			if err := json.Unmarshal(reported.Reported, &v); err != nil {
				return err
			}
			flatten("", v, cur)

			if first {
				fmt.Printf("%s  BASELINE\n", time.Now().Format("15:04:05"))
				for _, k := range sortedKeys(cur) {
					fmt.Printf("    %-28s %s\n", k, cur[k])
				}
				first = false
			} else {
				var lines []string
				for _, k := range sortedKeys(cur) {
					if old, ok := prev[k]; !ok {
						lines = append(lines, fmt.Sprintf("    + %-26s %s", k, cur[k]))
					} else if old != cur[k] {
						lines = append(lines, fmt.Sprintf("    %-28s %s -> %s", k, old, cur[k]))
					}
				}
				for _, k := range sortedKeys(prev) {
					if _, ok := cur[k]; !ok {
						lines = append(lines, fmt.Sprintf("    - %-26s (was %s)", k, prev[k]))
					}
				}
				if len(lines) > 0 {
					fmt.Printf("%s\n%s\n", time.Now().Format("15:04:05"), strings.Join(lines, "\n"))
				}
			}
			prev = cur
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
	}
	return nil
}

// flatten renders nested JSON as dotted scalar keys. The per-task "debug"
// block churns on every poll and would drown out real changes, so it is cut.
func flatten(prefix string, v any, out map[string]string) {
	if strings.Contains(prefix, "debug") {
		return
	}
	switch t := v.(type) {
	case map[string]any:
		for k, sub := range t {
			flatten(join(prefix, k), sub, out)
		}
	case []any:
		for i, sub := range t {
			flatten(fmt.Sprintf("%s[%d]", prefix, i), sub, out)
		}
	default:
		out[prefix] = fmt.Sprint(v)
	}
}

func join(prefix, k string) string {
	if prefix == "" {
		return k
	}
	return prefix + "." + k
}

func sortedKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func heatPumpCmd(ctx context.Context, s *iaqualink.Session, info iaqualink.DeviceInfo, cmd string, args []string) error {
	h, err := heatpump.New(info, s)
	if err != nil {
		return err
	}
	switch cmd {
	case "status":
		st, err := h.GetState(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("%s %s (%s, fw %s)\n", st.EquipmentType, st.Model, st.HeatingCapacity, st.FirmwareVersion)
		fmt.Printf("  water      %.1f\u00b0C%s\n", st.WaterTemp, sensorNote(st.WaterOK))
		fmt.Printf("  air        %.1f\u00b0C%s\n", st.AirTemp, sensorNote(st.AirOK))
		fmt.Printf("  setpoint   %.1f\u00b0C\n", st.TargetTemp)
		fmt.Printf("  power      %s\n", onOff(st.Power))
		fmt.Printf("  mode       %s\n", st.Mode)
		fmt.Printf("  cooling    %s\n", enabledDisabled(st.CoolingEnabled))
		fmt.Printf("  activity   %s\n", st.Activity)
		fmt.Printf("  fan        %d rpm\n", st.FanRPM)
		fmt.Printf("  compressor %d\n", st.CompressorSpeed)
		fmt.Printf("  error      %s\n", st.ErrorCode)
		fmt.Printf("  unconfirmed: hp=%d reason=%d\n", st.HeatingPriority, st.Reason)
		return nil

	case "mode":
		if len(args) == 0 {
			return fmt.Errorf("mode: need eco, smart or boost")
		}
		modes := map[string]heatpump.Mode{
			"eco": heatpump.ModeEco, "smart": heatpump.ModeSmart, "boost": heatpump.ModeBoost,
		}
		m, ok := modes[strings.ToLower(args[0])]
		if !ok {
			return fmt.Errorf("mode: %q is not one of eco, smart, boost", args[0])
		}
		if err := h.SetMode(ctx, m); err != nil {
			return err
		}
		fmt.Printf("mode requested: %s\n", m)
		return nil

	case "cooling":
		if len(args) == 0 {
			return fmt.Errorf("cooling: need on or off")
		}
		on := strings.EqualFold(args[0], "on")
		if !on && !strings.EqualFold(args[0], "off") {
			return fmt.Errorf("cooling: %q is not on or off", args[0])
		}
		if err := h.SetCoolingEnabled(ctx, on); err != nil {
			return err
		}
		fmt.Printf("cooling %s\n", enabledDisabled(on))
		return nil

	case "on", "off":
		if err := h.SetPower(ctx, cmd == "on"); err != nil {
			return err
		}
		fmt.Printf("power requested: %s\n", cmd)
		return nil
	case "set-temp":
		if len(args) == 0 {
			return fmt.Errorf("set-temp: need a target temperature in \u00b0C")
		}
		c, err := strconv.ParseFloat(args[0], 64)
		if err != nil {
			return fmt.Errorf("set-temp: %q is not a number", args[0])
		}
		if err := h.SetTargetTemperature(ctx, c); err != nil {
			return err
		}
		fmt.Printf("setpoint requested: %.1f\u00b0C\n", c)
		return nil
	}
	return fmt.Errorf("%s: not supported for heat pumps (try status, set-temp, shadow)", cmd)
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func enabledDisabled(b bool) string {
	if b {
		return "enabled"
	}
	return "disabled"
}

func sensorNote(ok bool) string {
	if ok {
		return ""
	}
	return "  (sensor disconnected)"
}

// --- helpers ---

func dump(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func deref(p *string) string {
	if p == nil {
		return "-"
	}
	return *p
}

func timeOrDash(d iaqualink.DeviceInfo) string {
	if d.LastActivityAt == nil {
		return "-"
	}
	return d.LastActivityAt.Local().Format("2006-01-02 15:04")
}
