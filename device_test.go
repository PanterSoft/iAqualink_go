package iaqualink

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestListDevicesSendsCredentialsAndDecodes covers the discovery path end to
// end: the legacy API is authenticated purely by query parameters, so a
// missing one silently yields a 401 in production.
func TestListDevicesSendsCredentialsAndDecodes(t *testing.T) {
	var gotPath string
	var gotQuery map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = map[string]string{}
		for k, v := range r.URL.Query() {
			gotQuery[k] = v[0]
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"id":1,"serial_number":"ABC123","name":"Pool Robot","device_type":"cyclonext","firmware_version":"1.2.3"},
			{"id":2,"serial_number":"DEF456","name":"Polaris","device_type":"i2d_robot"}
		]`))
	}))
	defer srv.Close()
	old := iarBase
	iarBase = srv.URL
	defer func() { iarBase = old }()

	devices, err := ListDevices(context.Background(), &Session{UserID: "42", AuthenticationToken: "tok"})
	if err != nil {
		t.Fatalf("ListDevices: %v", err)
	}
	if gotPath != "/devices.json" {
		t.Errorf("path = %q, want /devices.json", gotPath)
	}
	for k, want := range map[string]string{"user_id": "42", "authentication_token": "tok", "api_key": "EOOEMOW4YR6QNB07"} {
		if gotQuery[k] != want {
			t.Errorf("query %s = %q, want %q", k, gotQuery[k], want)
		}
	}
	if len(devices) != 2 {
		t.Fatalf("got %d devices, want 2", len(devices))
	}
	if devices[0].SerialNumber != "ABC123" || devices[0].DeviceType != DeviceTypeCycloneXT {
		t.Errorf("device 0 = %+v", devices[0])
	}
	if devices[0].FirmwareVersion == nil || *devices[0].FirmwareVersion != "1.2.3" {
		t.Errorf("firmware = %v, want 1.2.3", devices[0].FirmwareVersion)
	}
	if devices[1].FirmwareVersion != nil {
		t.Errorf("missing firmware should decode as nil, got %v", devices[1].FirmwareVersion)
	}
}

func TestListDevicesWithoutTokenIsNotAuthenticated(t *testing.T) {
	if _, err := ListDevices(context.Background(), &Session{UserID: "42"}); err != ErrNotAuthenticated {
		t.Errorf("err = %v, want ErrNotAuthenticated", err)
	}
}

func TestLoginRejectsTokenlessResponse(t *testing.T) {
	serve(t, `{"id":42,"authentication_token":"t","userPoolOAuth":{}}`)
	if _, err := Login(context.Background(), "e", "p"); err == nil {
		t.Fatal("want error for a login response carrying no tokens")
	}
}
