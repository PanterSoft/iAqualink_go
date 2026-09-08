// Command capture is a reverse-engineering helper tool.
//
// It reads a mitmproxy HAR export and pretty-prints iAqualink / Zodiac API
// calls with decoded payloads, redacting credentials automatically.
//
// Usage:
//
//	# Export a HAR from mitmproxy, then:
//	iaqualink-capture capture.har
//
//	# Or pipe mitmdump JSON output directly:
//	mitmdump -r capture.mitm --flow-detail 3 2>&1 | iaqualink-capture
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/PanterSoft/iAqualink_go/internal/hexcmd"
)

func main() {
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: iaqualink-capture [file]\n\n")
		fmt.Fprintf(os.Stderr, "Reads a mitmproxy HAR export from file or stdin and prints decoded API traffic.\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	var r io.Reader = os.Stdin
	if flag.NArg() > 0 {
		f, err := os.Open(flag.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		defer f.Close()
		r = f
	}

	if err := processStream(r); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

// HAREntry is a single HTTP exchange in HAR format.
type HAREntry struct {
	Request struct {
		Method  string `json:"method"`
		URL     string `json:"url"`
		Headers []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"headers"`
		PostData *struct {
			Text string `json:"text"`
		} `json:"postData"`
		QueryString []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"queryString"`
	} `json:"request"`
	Response struct {
		Status  int `json:"status"`
		Content struct {
			Text     string `json:"text"`
			MimeType string `json:"mimeType"`
		} `json:"content"`
	} `json:"response"`
}

// HARLog is the top-level HAR structure.
type HARLog struct {
	Log struct {
		Entries []HAREntry `json:"entries"`
	} `json:"log"`
}

func processStream(r io.Reader) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}

	// Try HAR format first.
	var har HARLog
	if err := json.Unmarshal(data, &har); err == nil && len(har.Log.Entries) > 0 {
		for _, e := range har.Log.Entries {
			printEntry(e)
		}
		return nil
	}

	// Fall back to newline-delimited JSON entries. Shadow and device lines can
	// be far larger than the 64 KB default token size.
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 16<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var e HAREntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			preview := line
			if len(preview) > 80 {
				preview = preview[:80]
			}
			fmt.Printf("  [skip non-JSON line: %s]\n", preview)
			continue
		}
		printEntry(e)
	}
	return scanner.Err()
}

func printEntry(e HAREntry) {
	fmt.Printf("\n━━━ %s %s\n", e.Request.Method, e.Request.URL)

	for _, q := range e.Request.QueryString {
		if isSensitive(q.Name) {
			fmt.Printf("  ? %s = [redacted]\n", q.Name)
		} else {
			fmt.Printf("  ? %s = %s\n", q.Name, q.Value)
		}
	}

	if e.Request.PostData != nil && e.Request.PostData.Text != "" {
		body := sanitizeJSON(e.Request.PostData.Text)
		fmt.Printf("  → body: %s\n", body)
	}

	fmt.Printf("  ← %d\n", e.Response.Status)
	if text := e.Response.Content.Text; text != "" {
		decoded := tryDecodeResponse(e.Request.URL, text)
		fmt.Printf("     %s\n", decoded)
	}
}

func tryDecodeResponse(reqURL, body string) string {
	if strings.Contains(reqURL, "execute_read_command") {
		type cmdResp struct {
			Command struct {
				Response string `json:"response"`
			} `json:"command"`
		}
		var cr cmdResp
		if err := json.Unmarshal([]byte(body), &cr); err == nil && cr.Command.Response != "" {
			hexResp := cr.Command.Response
			opcode, err := hexcmd.ResponseOpcode(hexResp)
			if err != nil {
				return fmt.Sprintf("HEX (unparsable opcode: %v): %s", err, hexResp)
			}
			switch opcode {
			case hexcmd.ResponseCodeStatus:
				if s, err := hexcmd.DecodeStatus(hexResp); err == nil {
					return fmt.Sprintf("STATUS: state=%s error=%s mode=%s minutesLeft=%d canisterFull=%v",
						s.State, s.Error, s.CleaningMode, s.MinutesLeft, s.CanisterFull)
				}
			case hexcmd.ResponseCodeSchedule:
				if sched, err := hexcmd.DecodeSchedule(hexResp); err == nil {
					var days []string
					for i, d := range sched.Days {
						if !d.Disabled() {
							days = append(days, fmt.Sprintf("%s %02d:%02d", hexcmd.DayNames[i], d.Hour, d.Minute))
						}
					}
					if len(days) == 0 {
						return "SCHEDULE: no days scheduled"
					}
					return fmt.Sprintf("SCHEDULE: %s", strings.Join(days, ", "))
				}
			}
			return fmt.Sprintf("HEX (opcode=0x%02X): %s", opcode, hexResp)
		}
	}

	var v any
	if err := json.Unmarshal([]byte(body), &v); err == nil {
		pretty, _ := json.MarshalIndent(redact(v), "     ", "  ")
		return string(pretty)
	}
	return body
}

// sensitiveSubstrings match (case-insensitively) any JSON key or query
// parameter whose value must never be printed. Substring matching is
// deliberate: the APIs use many spellings (IdToken, id_token, RefreshToken,
// authentication_token, SecretKey, ...) and a missed one leaks a credential.
var sensitiveSubstrings = []string{
	"password",
	"token",
	"secret",
	"credential",
	"api_key",
	"apikey",
	"accesskey",
	"session",
}

func isSensitive(key string) bool {
	k := strings.ToLower(key)
	for _, s := range sensitiveSubstrings {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

// redact walks decoded JSON and replaces every sensitive value in place.
func redact(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if isSensitive(k) {
				t[k] = "[redacted]"
			} else {
				t[k] = redact(val)
			}
		}
	case []any:
		for i, val := range t {
			t[i] = redact(val)
		}
	}
	return v
}

func sanitizeJSON(s string) string {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return s
	}
	b, _ := json.Marshal(redact(v))
	return string(b)
}
