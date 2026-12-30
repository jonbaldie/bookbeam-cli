package credentials

import "testing"

func TestRedactError(t *testing.T) {
	for _, message := range []string{"Invalid bearer token", "Invalid token: expired", "password: must be at least 8 characters", "No projects",
		"Missing bearer token", "Invalid bearer token provided", "password: is required", "password: must be at least 8 characters long",
		"The password: was invalid.", "refreshToken: has expired"} {
		if got := RedactError(message, ""); got != message {
			t.Errorf("%q became %q", message, got)
		}
	}
	for _, message := range []string{"Authorization: Bearer fixture", "Invalid token: fixture", "password: must be at least 8 characters; token=fixture", "Bearer fixture", "api_key=fixture", "Invalid bearer token abc123", "Bearer token provided: fixture", "token=expired", "Missing bearer token: fixture", "Bearer fixture and bearer token", "password: is required; token=fixture"} {
		if got := RedactError(message, ""); got != Mask {
			t.Errorf("%q became %q", message, got)
		}
	}
}

func TestSensitive(t *testing.T) {
	for _, key := range []string{"token", "access_token", "refreshToken", "clientSecret", "password", "api.key", "authorization"} {
		if !Sensitive(key) {
			t.Errorf("missed %s", key)
		}
	}
	for _, key := range []string{"token_id", "token_type", "next_page_token", "has_password"} {
		if Sensitive(key) {
			t.Errorf("masked %s", key)
		}
	}
}

func TestRedactKnownToken(t *testing.T) {
	if got := RedactError("Request with fixture failed", "fixture"); got != "Request with "+Mask+" failed" {
		t.Fatal(got)
	}
}
