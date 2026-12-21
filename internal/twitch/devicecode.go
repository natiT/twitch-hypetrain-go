package twitch

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
)

// The Device Code Flow requests are made directly instead of through helix:
// helix v2.34 sends the scopes as "scope", but Twitch's device endpoints read
// "scopes" and silently ignore the other name, which yields a token with no
// scopes at all (EventSub then answers 403 "subscription missing proper
// authorization").
// https://dev.twitch.tv/docs/authentication/getting-tokens-oauth/#device-code-grant-flow
// Variables, not constants, only so tests can point them at a local server.
var (
	deviceCodeURL  = "https://id.twitch.tv/oauth2/device"
	deviceTokenURL = "https://id.twitch.tv/oauth2/token"
)

const (
	deviceCodeGrantType = "urn:ietf:params:oauth:grant-type:device_code"
	deviceMaxBodyBytes  = 64 << 10
)

// PollOutcome is the result of one device token poll that did not fail.
type PollOutcome int

const (
	PollApproved PollOutcome = iota // the streamer approved; the token is set
	PollPending                     // not answered yet; poll again
	PollSlowDown                    // polled too fast; poll again, less often
)

type deviceCodeResponse struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

type deviceTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

// twitchErrorResponse is the body Twitch's OAuth endpoints send with a 4xx.
type twitchErrorResponse struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
}

// RequestDevicePrompt starts a Device Code Flow and returns the prompt to show
// the streamer plus the opaque device code used for polling.
func (auth *Authenticator) RequestDevicePrompt() (prompt DevicePrompt, deviceCode string, err error) {
	form := url.Values{
		"client_id": {auth.clientID},
		"scopes":    {strings.Join(auth.scopes, " ")},
	}
	var response deviceCodeResponse
	if postErr := auth.postForm(deviceCodeURL, form, &response); postErr != nil {
		return DevicePrompt{}, "", fmt.Errorf("requesting device code: %w", postErr)
	}
	if response.DeviceCode == "" {
		return DevicePrompt{}, "", errNoDeviceCode
	}

	prompt = DevicePrompt{
		UserCode:        response.UserCode,
		VerificationURI: response.VerificationURI,
		ExpiresInSec:    response.ExpiresIn,
		IntervalSec:     response.Interval,
	}
	return prompt, response.DeviceCode, nil
}

// PollDeviceToken asks once whether the streamer has approved the device code.
// PollPending / PollSlowDown mean "not yet": the caller waits and calls again
// (with a longer interval after PollSlowDown).
func (auth *Authenticator) PollDeviceToken(deviceCode string) (TokenSet, PollOutcome, error) {
	form := url.Values{
		"client_id":   {auth.clientID},
		"scopes":      {strings.Join(auth.scopes, " ")},
		"device_code": {deviceCode},
		"grant_type":  {deviceCodeGrantType},
	}
	var response deviceTokenResponse
	postErr := auth.postForm(deviceTokenURL, form, &response)
	if postErr != nil {
		message := postErr.Error()
		if strings.Contains(message, "authorization_pending") {
			return TokenSet{}, PollPending, nil
		}
		if strings.Contains(message, "slow_down") {
			return TokenSet{}, PollSlowDown, nil
		}
		return TokenSet{}, PollPending, fmt.Errorf("device authorization failed: %w", postErr)
	}
	if response.AccessToken == "" {
		return TokenSet{}, PollPending, errNoAccessToken
	}

	return TokenSet{
		AccessToken:  response.AccessToken,
		RefreshToken: response.RefreshToken,
		Expiry:       expiryFromNow(response.ExpiresIn),
	}, PollApproved, nil
}

// postForm POSTs a form to a Twitch OAuth endpoint and decodes a 200 response
// into target. Any other status becomes an error carrying Twitch's message
// (e.g. "authorization_pending").
func (auth *Authenticator) postForm(endpoint string, form url.Values, target any) error {
	response, err := auth.httpClient.PostForm(endpoint, form)
	if err != nil {
		return fmt.Errorf("posting to %s: %w", endpoint, err)
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			log.Printf("twitch: closing OAuth response: %v", closeErr)
		}
	}()

	body, readErr := io.ReadAll(io.LimitReader(response.Body, deviceMaxBodyBytes))
	if readErr != nil {
		return fmt.Errorf("reading response: %w", readErr)
	}
	if response.StatusCode != http.StatusOK {
		var twitchErr twitchErrorResponse
		if json.Unmarshal(body, &twitchErr) == nil && twitchErr.Message != "" {
			return fmt.Errorf("HTTP %d: %s", response.StatusCode, twitchErr.Message)
		}
		return fmt.Errorf("HTTP %d", response.StatusCode)
	}
	if decodeErr := json.Unmarshal(body, target); decodeErr != nil {
		return fmt.Errorf("decoding response: %w", decodeErr)
	}
	return nil
}
