package twitch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fakeSevenTV serves a global set and, for user "1337", a channel set. A
// globalStatus other than 200 simulates a 7TV outage.
func fakeSevenTV(t *testing.T, globalStatus int) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /global", func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(globalStatus)
		_, _ = writer.Write([]byte(`{"emotes":[{"id":"GLOBALPEPE01","name":"Pepe"},{"id":"GLOBALEZ0001","name":"EZ"}]}`))
	})
	mux.HandleFunc("GET /users/twitch/1337", func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(`{"emote_set":{"emotes":[{"id":"CHANNELEZ001","name":"EZ"},{"id":"CATJAM000001","name":"catJAM"}]}}`))
	})
	mux.HandleFunc("GET /users/twitch/", func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, `{"error":"user not found"}`, http.StatusNotFound)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	originalGlobal, originalUser := sevenTVGlobalSetURL, sevenTVUserURLBase
	sevenTVGlobalSetURL, sevenTVUserURLBase = server.URL+"/global", server.URL+"/users/twitch/"
	t.Cleanup(func() { sevenTVGlobalSetURL, sevenTVUserURLBase = originalGlobal, originalUser })
}

func TestSevenTVRefreshMergesChannelOverGlobal(t *testing.T) {
	fakeSevenTV(t, http.StatusOK)
	emotes := NewSevenTVEmotes()

	if err := emotes.refresh(context.Background(), "1337"); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		word    string
		wantURL string
	}{
		{name: "global only", word: "Pepe", wantURL: sevenTVEmoteURLBase + "GLOBALPEPE01" + sevenTVEmoteSize},
		{name: "channel overrides global", word: "EZ", wantURL: sevenTVEmoteURLBase + "CHANNELEZ001" + sevenTVEmoteSize},
		{name: "channel only", word: "catJAM", wantURL: sevenTVEmoteURLBase + "CATJAM000001" + sevenTVEmoteSize},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			emote, found := emotes.Lookup(testCase.word)
			if !found || emote.URL != testCase.wantURL {
				t.Errorf("Lookup(%q) = %+v, %v; want %s", testCase.word, emote, found, testCase.wantURL)
			}
		})
	}
	if _, found := emotes.Lookup("ez"); found {
		t.Error("lookup must be case-sensitive like 7TV")
	}
}

func TestSevenTVRefreshWithoutChannelAccountUsesGlobalOnly(t *testing.T) {
	fakeSevenTV(t, http.StatusOK)
	emotes := NewSevenTVEmotes()

	if err := emotes.refresh(context.Background(), "999"); err != nil {
		t.Fatalf("a channel without 7TV must not be an error: %v", err)
	}
	if _, found := emotes.Lookup("Pepe"); !found {
		t.Error("global emote missing")
	}
	if _, found := emotes.Lookup("catJAM"); found {
		t.Error("channel emote of another user leaked in")
	}
}

func TestSevenTVOutageKeepsPreviousEmotes(t *testing.T) {
	fakeSevenTV(t, http.StatusOK)
	emotes := NewSevenTVEmotes()
	if err := emotes.refresh(context.Background(), "1337"); err != nil {
		t.Fatal(err)
	}

	fakeSevenTV(t, http.StatusServiceUnavailable)
	if err := emotes.refresh(context.Background(), "1337"); err == nil {
		t.Fatal("expected an error during the outage")
	}

	if _, found := emotes.Lookup("catJAM"); !found {
		t.Error("emotes from the last good refresh were dropped")
	}
}
