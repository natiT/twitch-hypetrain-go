package twitch

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// fakeTwitchOAuth answers the device and token endpoints and records the
// scopes form field each request carried.
func fakeTwitchOAuth(t *testing.T, receivedScopes *[]string, tokenStatus int, tokenBody string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if err := request.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		*receivedScopes = append(*receivedScopes, request.PostForm.Get("scopes"))
		writer.Header().Set("Content-Type", "application/json")
		if request.URL.Path == "/device" {
			_, _ = writer.Write([]byte(`{"device_code":"dev123","user_code":"ABCD1234","verification_uri":"https://www.twitch.tv/activate?device-code=ABCD1234","expires_in":1800,"interval":5}`))
			return
		}
		writer.WriteHeader(tokenStatus)
		_, _ = writer.Write([]byte(tokenBody))
	}))
	t.Cleanup(server.Close)

	originalDevice, originalToken := deviceCodeURL, deviceTokenURL
	deviceCodeURL, deviceTokenURL = server.URL+"/device", server.URL+"/token"
	t.Cleanup(func() { deviceCodeURL, deviceTokenURL = originalDevice, originalToken })
}

func TestDeviceFlowSendsScopesUnderTwitchsFieldName(t *testing.T) {
	var receivedScopes []string
	fakeTwitchOAuth(t, &receivedScopes, http.StatusOK, `{"access_token":"tok","refresh_token":"ref","expires_in":14000}`)
	auth, err := NewAuthenticator("testclientid0123456789abcdefgh")
	if err != nil {
		t.Fatal(err)
	}

	prompt, deviceCode, err := auth.RequestDevicePrompt()
	if err != nil {
		t.Fatal(err)
	}
	token, outcome, err := auth.PollDeviceToken(deviceCode)
	if err != nil || outcome != PollApproved {
		t.Fatalf("poll: token %+v outcome %v err %v", token, outcome, err)
	}

	want := ScopeHypeTrain + " " + ScopeUserReadChat
	for index, scopes := range receivedScopes {
		if scopes != want {
			t.Errorf("request %d scopes = %q, want %q", index, scopes, want)
		}
	}
	if prompt.UserCode != "ABCD1234" || token.AccessToken != "tok" {
		t.Errorf("prompt %+v token %+v", prompt, token)
	}
}

func TestPollDeviceTokenOutcomes(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		body        string
		wantOutcome PollOutcome
		wantErr     bool
	}{
		{
			name:        "streamer has not answered yet",
			status:      http.StatusBadRequest,
			body:        `{"status":400,"message":"authorization_pending"}`,
			wantOutcome: PollPending,
		},
		{
			name:        "polling too fast",
			status:      http.StatusBadRequest,
			body:        `{"status":400,"message":"slow_down"}`,
			wantOutcome: PollSlowDown,
		},
		{
			name:    "streamer denied access",
			status:  http.StatusBadRequest,
			body:    `{"status":400,"message":"access_denied"}`,
			wantErr: true,
		},
		{
			name:    "approved but no token in the answer",
			status:  http.StatusOK,
			body:    `{}`,
			wantErr: true,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			var receivedScopes []string
			fakeTwitchOAuth(t, &receivedScopes, testCase.status, testCase.body)
			auth, err := NewAuthenticator("testclientid0123456789abcdefgh")
			if err != nil {
				t.Fatal(err)
			}

			_, outcome, pollErr := auth.PollDeviceToken("dev123")

			if (pollErr != nil) != testCase.wantErr {
				t.Fatalf("err = %v, wantErr %v", pollErr, testCase.wantErr)
			}
			if !testCase.wantErr && outcome != testCase.wantOutcome {
				t.Fatalf("outcome = %v, want %v", outcome, testCase.wantOutcome)
			}
		})
	}
}
