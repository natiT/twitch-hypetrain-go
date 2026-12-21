package twitch

import (
	"context"
	"log"
	"sync"
)

// SampleEmotes provides 7TV emote URLs for the setup page's test triggers. It
// loads on first use, and again when the logged-in channel changes, so it works
// without a Twitch connection.
type SampleEmotes struct {
	sevenTV *SevenTVEmotes

	mutex        sync.Mutex
	urls         []string
	loadedUserID string
}

func NewSampleEmotes() *SampleEmotes {
	return &SampleEmotes{sevenTV: NewSevenTVEmotes()}
}

// URLs returns the global 7TV emotes, plus the channel's when twitchUserID is
// set. It returns nil while 7TV cannot be reached; the next call tries again.
func (samples *SampleEmotes) URLs(ctx context.Context, twitchUserID string) []string {
	samples.mutex.Lock()
	defer samples.mutex.Unlock()

	if len(samples.urls) > 0 && samples.loadedUserID == twitchUserID {
		return samples.urls
	}
	if err := samples.sevenTV.refresh(ctx, twitchUserID); err != nil {
		log.Printf("7tv: sample emotes: %v", err)
		return samples.urls
	}
	samples.urls = samples.sevenTV.urls()
	samples.loadedUserID = twitchUserID
	return samples.urls
}

func (emotes *SevenTVEmotes) urls() []string {
	emotes.mutex.RLock()
	defer emotes.mutex.RUnlock()
	urls := make([]string, 0, len(emotes.byName))
	for _, emote := range emotes.byName {
		urls = append(urls, emote.URL)
	}
	return urls
}
