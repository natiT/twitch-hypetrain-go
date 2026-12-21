package twitch

import (
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	envMockURL        = "TWITCH_EVENTSUB_MOCK_URL"
	envMockUserID     = "TWITCH_MOCK_USER_ID"
	defaultMockUserID = "1337"

	realSubscriptionURL = "https://api.twitch.tv/helix/eventsub/subscriptions"
)

// mockSettings points the controller at a local Twitch CLI mock server
// (`twitch event websocket start-server`) instead of Twitch. It is enabled only
// by the TWITCH_EVENTSUB_MOCK_URL environment variable and exists purely for
// local testing: real token validation is skipped and a fixed broadcaster ID is
// used.
type mockSettings struct {
	enabled         bool
	websocketURL    string
	subscriptionURL string
	userID          string
}

// MockEnabled reports whether the local mock server is configured via
// TWITCH_EVENTSUB_MOCK_URL.
func MockEnabled() bool {
	return mockSettingsFromEnv().enabled
}

func mockSettingsFromEnv() mockSettings {
	base := strings.TrimRight(os.Getenv(envMockURL), "/")
	if base == "" {
		return mockSettings{}
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" {
		return mockSettings{}
	}

	websocketScheme := "ws"
	if parsed.Scheme == "https" {
		websocketScheme = "wss"
	}
	userID := os.Getenv(envMockUserID)
	if userID == "" {
		userID = defaultMockUserID
	}

	return mockSettings{
		enabled:         true,
		websocketURL:    websocketScheme + "://" + parsed.Host + "/ws",
		subscriptionURL: base + "/eventsub/subscriptions",
		userID:          userID,
	}
}

// tokenSet returns the stand-in token used against the mock server.
func (settings mockSettings) tokenSet() TokenSet {
	return TokenSet{
		AccessToken: "mock-access-token",
		UserID:      settings.userID,
		Login:       "mock_broadcaster",
		Expiry:      time.Now().Add(24 * time.Hour),
	}
}
