package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/jonbaldie/bookbeam-cli/pkg/client"
	"github.com/jonbaldie/bookbeam-cli/pkg/output"
	"github.com/spf13/cobra"
)

type DeviceCodeResponse struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

type DeviceTokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	TokenID     int    `json:"token_id"`
	TeamID      int    `json:"team_id"`
}

type UserProfileResponse struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	CurrentTeam *struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"current_team,omitempty"`
}

// authResult is the --json document for a completed login or logout.
type authResult struct {
	LoggedIn bool   `json:"logged_in"`
	Host     string `json:"host"`
}

func requestDeviceCode(ctx context.Context, a *app) (DeviceCodeResponse, error) {
	var deviceResp DeviceCodeResponse
	codePayload := map[string]string{
		"client_id": "bookbeam-cli",
	}
	rawResp, err := a.apiCli.PostWithContext(ctx, "/api/v1/oauth/device/code", codePayload)
	if err != nil {
		return deviceResp, fmt.Errorf("failed to request device authorization code: %w", err)
	}

	if err := json.Unmarshal(rawResp, &deviceResp); err != nil {
		return deviceResp, fmt.Errorf("invalid server response: %w", err)
	}
	if err := validateDeviceVerificationURL(deviceResp.VerificationURIComplete, a.settings.Host()); err != nil {
		return deviceResp, err
	}

	return deviceResp, nil
}

func loginCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "login",
		Short:       "Authenticate with BookBeam via browser or direct token",
		Annotations: map[string]string{publicCommand: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.settings.CheckLoginHost(); err != nil {
				return err
			}
			directToken, _ := cmd.Flags().GetString("token")
			if directToken != "" {
				if err := saveToken(a, directToken); err != nil {
					return err
				}
				return a.printer.Success(authResult{LoggedIn: true, Host: a.settings.Host()}, "✓ Authentication token saved successfully.")
			}

			a.printer.Info(fmt.Sprintf("Initiating device login with %s...", a.settings.Host()))

			deviceResp, err := requestDeviceCode(cmd.Context(), a)
			if err != nil {
				return err
			}
			a.printer.Info("")
			a.printer.Info(fmt.Sprintf("! Your one-time verification code is: %s", deviceResp.UserCode))
			a.printer.Info(fmt.Sprintf("- Open verification page: %s", deviceResp.VerificationURIComplete))
			a.printer.Info("")

			a.openURL(deviceResp.VerificationURIComplete)

			a.printer.Info("Waiting for authorization in browser...")

			token, err := pollDeviceToken(cmd.Context(), a.apiCli, deviceResp, a.sleep)
			if err != nil {
				return err
			}
			if err := cmd.Context().Err(); err != nil {
				return err
			}
			if err := saveToken(a, token); err != nil {
				return err
			}

			a.printer.Info("")
			return a.printer.Success(authResult{LoggedIn: true, Host: a.settings.Host()}, "✓ Successfully authenticated! Logged in to BookBeam.")
		},
	}
	cmd.Flags().String("token", "", "Authenticate directly with an API personal access token")
	return cmd
}

func logoutCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:         "logout",
		Short:       "Log out of BookBeam and remove saved credentials",
		Annotations: map[string]string{publicCommand: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.settings.StoreToken(""); err != nil {
				return fmt.Errorf("failed to update config file: %w", err)
			}
			return a.printer.Success(authResult{LoggedIn: false, Host: a.settings.Host()}, "✓ Logged out successfully.")
		},
	}
}

func whoamiCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Display the currently authenticated user and team",
		RunE: func(cmd *cobra.Command, args []string) error {
			rawResp, err := a.apiCli.GetWithContext(cmd.Context(), "/api/v1/user", nil)
			if err != nil {
				return fmt.Errorf("failed to get user details: %w", err)
			}

			var profile UserProfileResponse
			doc, err := decodeWithDocument(rawResp, &profile)
			if err != nil {
				return fmt.Errorf("failed to parse profile response: %w", err)
			}

			doc.Set("api_host", a.settings.Host())

			teamName := "Personal"
			if profile.CurrentTeam != nil && profile.CurrentTeam.Name != "" {
				teamName = profile.CurrentTeam.Name
			}

			return a.printer.Display(output.View{
				Headers: []string{"Property", "Value"},
				Rows: [][]string{
					{"Name", profile.Name},
					{"Email", profile.Email},
					{"Active Team", teamName},
					{"API Host", a.settings.Host()},
				},
				Data: doc,
			})
		},
	}
}

func openBrowser(url string) {
	_ = browserCommand(runtime.GOOS, url).Start()
}

// browserCommand returns the platform's command for opening url in the default browser.
func browserCommand(goos, url string) *exec.Cmd {
	switch goos {
	case "darwin":
		return exec.Command("open", url)
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	}
	return exec.Command("xdg-open", url)
}

func authCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Manage authentication and tokens",
	}
	cmd.AddCommand(loginCmd(a), logoutCmd(a), whoamiCmd(a))
	return cmd
}

func saveToken(a *app, token string) error {
	if err := a.settings.StoreToken(token); err != nil {
		return fmt.Errorf("failed to save token to config: %w", err)
	}
	return nil
}

// pollDeviceToken polls the token endpoint until the user approves the device code, it expires, or the server refuses it.
func pollDeviceToken(ctx context.Context, apiCli *client.Client, deviceResp DeviceCodeResponse, sleep func(context.Context, time.Duration) error) (string, error) {
	pollInterval := deviceResp.Interval
	if pollInterval < 1 {
		pollInterval = 5
	}

	deadline := time.Now().Add(time.Duration(deviceResp.ExpiresIn) * time.Second)
	tokenPayload := map[string]string{
		"grant_type":  "urn:ietf:params:oauth:grant-type:device_code",
		"device_code": deviceResp.DeviceCode,
		"client_id":   "bookbeam-cli",
	}

	for time.Now().Before(deadline) {
		if err := sleep(ctx, time.Duration(pollInterval)*time.Second); err != nil {
			return "", err
		}

		tokenRaw, err := apiCli.PostWithContext(ctx, "/api/v1/oauth/device/token", tokenPayload)
		if err == nil {
			return parseDeviceToken(tokenRaw)
		}

		extra, err := pollBackoff(err)
		if err != nil {
			return "", err
		}
		pollInterval += extra
	}
	return "", fmt.Errorf("device authorization timed out; please run 'bookbeam auth login' again")
}

func parseDeviceToken(raw []byte) (string, error) {
	var tokenResp DeviceTokenResponse
	if err := json.Unmarshal(raw, &tokenResp); err != nil {
		return "", fmt.Errorf("failed to parse token response: %w", err)
	}
	if strings.TrimSpace(tokenResp.AccessToken) == "" {
		return "", errors.New("server returned an empty access token")
	}
	return tokenResp.AccessToken, nil
}

// pollBackoff returns the extra seconds to wait before polling again, or the error that ends polling.
func pollBackoff(err error) (int, error) {
	apiErr, ok := err.(*client.APIError)
	if !ok || apiErr.StatusCode == http.StatusUnauthorized {
		return 0, err
	}
	switch apiErr.ErrorType {
	case "authorization_pending":
		return 0, nil
	case "slow_down":
		return 5, nil
	}
	return 0, fmt.Errorf("authorization failed: %s", apiErr.ErrorDescription)
}
