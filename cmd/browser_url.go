package cmd

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"
)

func parseBrowserURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	host := u.Hostname()
	if host == "" {
		return nil, errors.New("missing host")
	}
	if u.User != nil {
		return nil, errors.New("userinfo is not allowed")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && isLoopbackHost(host)) {
		return nil, fmt.Errorf("scheme %q is not allowed for host %q", u.Scheme, host)
	}
	return u, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

func validateDeviceVerificationURL(rawURL, apiHost string) error {
	u, err := parseBrowserURL(rawURL)
	if err != nil {
		return fmt.Errorf("invalid verification URL: %w", err)
	}
	if !matchesOrigin(u, apiHost) {
		return errors.New("invalid verification URL: origin does not match API host")
	}
	return nil
}

func matchesOrigin(u *url.URL, apiHost string) bool {
	apiURL, err := url.Parse(apiHost)
	return err == nil && u.Scheme == apiURL.Scheme &&
		strings.EqualFold(u.Hostname(), apiURL.Hostname()) && effectivePort(u) == effectivePort(apiURL)
}

func validateCheckoutURL(rawURL, apiHost string) error {
	u, err := parseBrowserURL(rawURL)
	if err != nil {
		return fmt.Errorf("invalid checkout URL: %w", err)
	}
	host := strings.ToLower(u.Hostname())
	if !isLemonSqueezyHost(host) && !(isLoopbackHost(host) && matchesOrigin(u, apiHost)) {
		return fmt.Errorf("invalid checkout URL: host %q is not allowed", u.Hostname())
	}
	return nil
}

func isLemonSqueezyHost(host string) bool {
	if host == "lemonsqueezy.com" {
		return true
	}
	prefix, ok := strings.CutSuffix(host, ".lemonsqueezy.com")
	if !ok {
		return false
	}
	return !slices.Contains(strings.Split(prefix, "."), "")
}
