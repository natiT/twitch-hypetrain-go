package twitch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSampleEmotesLoadsGlobalSetWithoutLogin(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		if _, err := writer.Write([]byte(`{"emotes":[{"id":"abc","name":"catJAM"}]}`)); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	previousURL := sevenTVGlobalSetURL
	sevenTVGlobalSetURL = server.URL
	defer func() { sevenTVGlobalSetURL = previousURL }()

	samples := NewSampleEmotes()
	first := samples.URLs(context.Background(), "")
	samples.URLs(context.Background(), "")

	if len(first) != 1 || first[0] != sevenTVEmoteURLBase+"abc"+sevenTVEmoteSize {
		t.Errorf("urls = %v", first)
	}
	if requests != 1 {
		t.Errorf("requests = %d, want 1 (cached)", requests)
	}
}
