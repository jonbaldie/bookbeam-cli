package cmd

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestSecurityDeviceLoginRejectsUnsafeVerificationURL(t *testing.T) {
	cases := []struct {
		name         string
		overrideHost string
		uri          func(baseURL string) string
	}{
		{
			name: "file scheme",
			uri:  func(string) string { return "file:///etc/passwd" },
		},
		{
			name: "javascript scheme",
			uri:  func(string) string { return "javascript:alert(1)" },
		},
		{
			name: "empty url",
			uri:  func(string) string { return "" },
		},
		{
			name: "malformed url",
			uri:  func(string) string { return "://bad-url" },
		},
		{
			name: "missing hostname",
			uri:  func(string) string { return "https:///oauth/device" },
		},
		{
			name: "mismatched host",
			uri:  func(string) string { return "https://evil.example.com/oauth/device?code=ABCD" },
		},
		{
			name: "mismatched port",
			uri:  func(string) string { return "http://127.0.0.1:1/oauth/device?code=ABCD" },
		},
		{
			name: "userinfo present",
			uri: func(baseURL string) string {
				return strings.Replace(baseURL, "http://", "http://user:pass@", 1) + "/oauth/device"
			},
		},
		{
			name:         "non-loopback http even when host is non-loopback http",
			overrideHost: "http://evil.example",
			uri:          func(string) string { return "http://evil.example/oauth/device?code=ABCD" },
		},
		{
			name:         "non-loopback localhost prefix spoof",
			overrideHost: "http://localhost.evil.com",
			uri:          func(string) string { return "http://localhost.evil.com/oauth/device" },
		},
		{
			name:         "non-loopback ip prefix spoof",
			overrideHost: "http://127.0.0.1.evil.com",
			uri:          func(string) string { return "http://127.0.0.1.evil.com/oauth/device" },
		},
		{
			name:         "non-loopback ipv4 address over http",
			overrideHost: "http://192.168.1.10",
			uri:          func(string) string { return "http://192.168.1.10/oauth/device" },
		},
		{
			name:         "non-loopback ipv6 address over http",
			overrideHost: "http://[2001:db8::1]",
			uri:          func(string) string { return "http://[2001:db8::1]/oauth/device" },
		},
		{
			name:         "explicit non-default port mismatch on https",
			overrideHost: "https://bookbeam.app:8443",
			uri:          func(string) string { return "https://bookbeam.app/oauth/device" },
		},
		{
			name:         "scheme default port mismatch",
			overrideHost: "http://bookbeam.app",
			uri:          func(string) string { return "https://bookbeam.app/oauth/device" },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			arbIsolate(t)
			var h *arbHarness
			s := &arbDeviceServer{codeStatus: 200}
			s.reply(200, `{"access_token":"must-not-poll"}`)
			h = arbNewHarness(t, func(w http.ResponseWriter, r *http.Request) {
				s.codeBody = fmt.Sprintf(`{"device_code":"dev-1","user_code":"ABCD-EFGH","verification_uri_complete":%q,"expires_in":600,"interval":1}`, tc.uri(h.baseURL))
				s.handler(t)(w, r)
			}, false)
			if strings.HasPrefix(tc.overrideHost, "http://") {
				if err := validateDeviceVerificationURL(tc.uri(h.baseURL), tc.overrideHost); err == nil {
					t.Fatal("accepted insecure verification URL")
				}
				return
			}
			if tc.overrideHost != "" {
				h.a.settings = testSettingsIn(t, h.configDir, tc.overrideHost, "prior-token")
			}

			err := arbRun(t, loginCmd(h.a))
			if err == nil {
				t.Fatalf("expected error for unsafe verification URL, got nil (opened=%v)", h.opened)
			}
			if len(h.opened) != 0 {
				t.Errorf("openURL must not be called, got %v", h.opened)
			}
			if len(s.tokenPayloads) != 0 {
				t.Errorf("token endpoint must not be polled, got %d polls", len(s.tokenPayloads))
			}
			if strings.Contains(h.out.String(), "Open verification page:") || strings.Contains(h.out.String(), "Waiting for authorization") {
				t.Errorf("unsafe verification prompt must not be printed, got %q", h.out.String())
			}
		})
	}
}

func TestSecurityBillingCheckoutRejectsUnsafeURL(t *testing.T) {
	cases := []struct {
		name string
		url  string
		json bool
	}{
		{name: "file scheme", url: "file:///etc/passwd"},
		{name: "javascript scheme", url: "javascript:alert(1)"},
		{name: "malformed url", url: "://bad-url"},
		{name: "missing hostname", url: "https:///checkout/123"},
		{name: "disallowed host", url: "https://evil.example.com/checkout/123"},
		{name: "suffix spoof notlemonsqueezy", url: "https://notlemonsqueezy.com/checkout/123"},
		{name: "subdomain spoof", url: "https://lemonsqueezy.com.evil.com/checkout/123"},
		{name: "leading dot trickery", url: "https://.lemonsqueezy.com/checkout/123"},
		{name: "empty label trickery", url: "https://foo..lemonsqueezy.com/checkout/123"},
		{name: "trailing dot trickery", url: "https://lemonsqueezy.com./checkout/123"},
		{name: "non-loopback http on lemonsqueezy", url: "http://bookbeam.lemonsqueezy.com/checkout/123"},
		{name: "userinfo on lemonsqueezy", url: "https://user:pass@bookbeam.lemonsqueezy.com/checkout/123"},
		{name: "json mode rejects disallowed host", url: "https://evil.example.com/checkout/123", json: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := arbNewHarness(t, func(w http.ResponseWriter, r *http.Request) {
				arbWriteJSON(w, 200, fmt.Sprintf(`{"active_offer":{"checkout_url":%q}}`, tc.url))
			}, tc.json)

			err := arbRun(t, billingCheckoutCmd(h.a))
			if err == nil {
				t.Fatalf("expected error for unsafe checkout URL %q, got nil (opened=%v)", tc.url, h.opened)
			}
			if len(h.opened) != 0 {
				t.Errorf("openURL must not be called, got %v", h.opened)
			}
			if h.out.Len() != 0 {
				t.Errorf("Launch output must not be printed, got %q", h.out.String())
			}
		})
	}
}

func TestSecurityDeviceLoginRejectsEmptyAccessToken(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "missing access_token", body: `{"token_type":"Bearer"}`},
		{name: "empty access_token", body: `{"access_token":""}`},
		{name: "whitespace access_token", body: `{"access_token":"   \t\n  "}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			arbIsolate(t)
			if tok, err := parseDeviceToken([]byte(tc.body)); err == nil || tok != "" {
				t.Errorf("parseDeviceToken(%s) = (%q, %v), want error", tc.body, tok, err)
			}

			var h *arbHarness
			s := &arbDeviceServer{codeStatus: 200}
			s.reply(200, tc.body)
			h = arbNewHarness(t, func(w http.ResponseWriter, r *http.Request) {
				s.codeBody = fmt.Sprintf(`{"device_code":"dev-1","user_code":"ABCD-EFGH","verification_uri_complete":"%s/oauth/device?code=ABCD-EFGH","expires_in":600,"interval":1}`, h.baseURL)
				s.handler(t)(w, r)
			}, false)
			h.a.settings = testSettingsIn(t, h.configDir, h.baseURL, "existing-secret-token")

			err := arbRun(t, loginCmd(h.a))
			if err == nil || !strings.Contains(err.Error(), "empty access token") {
				t.Fatalf("expected empty access token error for %s, got %v", tc.name, err)
			}
			if len(s.tokenPayloads) != 1 {
				t.Errorf("expected exactly 1 token poll call, got %d", len(s.tokenPayloads))
			}
			if strings.Contains(h.out.String(), "Successfully authenticated") {
				t.Errorf("must not print success message, got %q", h.out.String())
			}
			if h.a.settings.Token() != "existing-secret-token" {
				t.Errorf("in-memory token overwritten: got %q", h.a.settings.Token())
			}
			if cfg := arbSavedConfig(t, h.configDir); cfg.Token != "existing-secret-token" {
				t.Errorf("saved config token overwritten: got %+v", cfg)
			}
		})
	}
}

func TestSecurityDeviceVerificationURLCases(t *testing.T) {
	valid := []struct {
		name    string
		url     string
		apiHost string
	}{
		{"https exact match", "https://bookbeam.app/oauth/device?code=ABCD", "https://bookbeam.app"},
		{"https case-insensitive host", "https://BOOKBEAM.APP/oauth/device", "https://bookbeam.app"},
		{"https explicit default port", "https://bookbeam.app:443/oauth/device", "https://bookbeam.app"},
		{"https implicit matches explicit 443", "https://bookbeam.app/oauth/device", "https://bookbeam.app:443"},
		{"https custom port match", "https://bookbeam.app:8443/oauth/device", "https://bookbeam.app:8443"},
		{"http localhost explicit default port", "http://localhost:80/oauth/device", "http://localhost"},
		{"http localhost implicit matches explicit 80", "http://localhost/oauth/device", "http://LOCALHOST:80"},
		{"http loopback 127.x.y.z", "http://127.1.2.3:8080/oauth/device", "http://127.1.2.3:8080"},
		{"http ipv6 loopback", "http://[::1]:8080/oauth/device", "http://[::1]:8080"},
		{"https loopback", "https://127.0.0.1:8443/oauth/device", "https://127.0.0.1:8443"},
	}
	for _, tc := range valid {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			if err := validateDeviceVerificationURL(tc.url, tc.apiHost); err != nil {
				t.Errorf("validateDeviceVerificationURL(%q, %q) = %v, want nil", tc.url, tc.apiHost, err)
			}
		})
	}

	invalid := []struct {
		name    string
		url     string
		apiHost string
	}{
		{"loopback scheme downgrade", "http://localhost:443/oauth/device", "https://localhost"},
		{"ftp on loopback", "ftp://localhost/oauth/device", "http://localhost"},
		{"http default 80 vs explicit 443", "http://localhost:443/oauth/device", "http://localhost"},
		{"https default 443 vs explicit 80", "https://bookbeam.app:80/oauth/device", "https://bookbeam.app"},
		{"non-loopback http with port 443", "http://bookbeam.app:443/oauth/device", "https://bookbeam.app"},
		{"localhost vs 127.0.0.1 mismatch", "http://127.0.0.1:8080/oauth/device", "http://localhost:8080"},
		{"invalid apiHost url", "https://bookbeam.app/oauth/device", "://bad-host"},
		{"empty apiHost", "https://bookbeam.app/oauth/device", ""},
		{"apiHost missing hostname", "https://bookbeam.app/oauth/device", "https:///path"},
	}
	for _, tc := range invalid {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			if err := validateDeviceVerificationURL(tc.url, tc.apiHost); err == nil {
				t.Errorf("validateDeviceVerificationURL(%q, %q) = nil, want error", tc.url, tc.apiHost)
			}
		})
	}
}

func TestSecurityBillingCheckoutAllowsValidURLs(t *testing.T) {
	valid := []string{
		"https://lemonsqueezy.com/checkout/buy/123",
		"https://bookbeam.lemonsqueezy.com/checkout/buy/123",
		"https://SUB.BOOKBEAM.LEMONSQUEEZY.COM/checkout/buy/123",
		"http://localhost:8080/checkout/123",
		"http://LOCALHOST/checkout/123",
		"https://localhost/checkout/123",
		"http://127.0.0.1:8080/checkout/123",
		"http://127.1.2.3:8080/checkout/123",
		"http://[::1]:8080/checkout/123",
	}
	for _, rawURL := range valid {
		t.Run(rawURL, func(t *testing.T) {
			h := arbNewHarness(t, func(w http.ResponseWriter, r *http.Request) {
				arbWriteJSON(w, 200, fmt.Sprintf(`{"active_offer":{"checkout_url":%q}}`, rawURL))
			}, false)
			if !strings.Contains(rawURL, "lemonsqueezy.com") {
				h.a.settings = testSettings(t, strings.TrimSuffix(rawURL, "/checkout/123"), "fixture")
			}
			if err := arbRun(t, billingCheckoutCmd(h.a)); err != nil {
				t.Fatalf("billingCheckoutCmd(%q) failed: %v", rawURL, err)
			}
			if len(h.opened) != 1 || h.opened[0] != rawURL {
				t.Errorf("opened = %v, want [%s]", h.opened, rawURL)
			}
		})
	}

	extraInvalid := []string{
		"https://.foo.lemonsqueezy.com/checkout/123",
		"ftp://localhost/checkout/123",
		"http://localhost.evil.com/checkout/123",
		"http://127.0.0.1.evil.com/checkout/123",
		"http://192.168.1.10/checkout/123",
		"https://192.168.1.10/checkout/123",
		"http://[2001:db8::1]/checkout/123",
	}
	for _, rawURL := range extraInvalid {
		t.Run("invalid/"+rawURL, func(t *testing.T) {
			if err := validateCheckoutURL(rawURL, "https://bookbeam.app"); err == nil {
				t.Errorf("validateCheckoutURL(%q) = nil, want error", rawURL)
			}
		})
	}
}

func TestCheckoutRejectsUnrelatedLocalService(t *testing.T) {
	h := arbNewHarness(t, func(w http.ResponseWriter, r *http.Request) {
		arbWriteJSON(w, 200, `{"active_offer":{"checkout_url":"http://localhost:8123/checkout"}}`)
	}, false)
	if err := arbRun(t, billingCheckoutCmd(h.a)); err == nil || len(h.opened) != 0 {
		t.Errorf("unexpected checkout launch, err=%v", err)
	}
}
