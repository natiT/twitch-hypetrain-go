package twitch

import "testing"

func TestMockSettingsDisabledWithoutEnv(t *testing.T) {
	t.Setenv(envMockURL, "")
	if mockSettingsFromEnv().enabled {
		t.Fatal("mock settings should be disabled when the env var is empty")
	}
}

func TestMockSettingsDerivesURLs(t *testing.T) {
	t.Setenv(envMockURL, "http://127.0.0.1:8080/")
	t.Setenv(envMockUserID, "")

	settings := mockSettingsFromEnv()
	if !settings.enabled {
		t.Fatal("expected mock settings to be enabled")
	}
	if settings.websocketURL != "ws://127.0.0.1:8080/ws" {
		t.Errorf("websocketURL = %q", settings.websocketURL)
	}
	if settings.subscriptionURL != "http://127.0.0.1:8080/eventsub/subscriptions" {
		t.Errorf("subscriptionURL = %q", settings.subscriptionURL)
	}
	if settings.userID != defaultMockUserID {
		t.Errorf("userID = %q, want default %q", settings.userID, defaultMockUserID)
	}
}

func TestMockSettingsHonoursUserIDAndTLS(t *testing.T) {
	t.Setenv(envMockURL, "https://mock.example:9000")
	t.Setenv(envMockUserID, "424242")

	settings := mockSettingsFromEnv()
	if settings.websocketURL != "wss://mock.example:9000/ws" {
		t.Errorf("websocketURL = %q", settings.websocketURL)
	}
	if settings.userID != "424242" {
		t.Errorf("userID = %q", settings.userID)
	}
}
