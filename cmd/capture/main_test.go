package main

import (
	"strings"
	"testing"
)

// A real login response: none of its credentials may reach stdout.
const loginBody = `{"authentication_token":"AT","session_id":"SID",
"credentials":{"SecretKey":"SK","SessionToken":"ST","IdentityId":"II"},
"userPoolOAuth":{"IdToken":"IDT","AccessToken":"ACT","RefreshToken":"RT"},
"devices":[{"serial_number":"SN","api_key":"AK"}]}`

func TestLoginResponseIsRedacted(t *testing.T) {
	out := tryDecodeResponse("https://prod.zodiac-io.com/users/v1/login", loginBody)
	for _, secret := range []string{"AT", "SID", "SK", "ST", "II", "IDT", "ACT", "RT", "AK"} {
		if strings.Contains(out, `"`+secret+`"`) {
			t.Errorf("leaked %q in output:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, "SN") {
		t.Errorf("non-sensitive field dropped:\n%s", out)
	}
}

func TestRequestBodyIsRedacted(t *testing.T) {
	got := sanitizeJSON(`{"apiKey":"K","email":"e@x","password":"p"}`)
	if strings.Contains(got, `"p"`) || strings.Contains(got, `"K"`) {
		t.Errorf("credential leaked: %s", got)
	}
	if !strings.Contains(got, "e@x") {
		t.Errorf("email dropped: %s", got)
	}
}
