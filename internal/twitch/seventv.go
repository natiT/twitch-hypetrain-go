package twitch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"
)

// Variables, not constants, only so tests can point them at a local server.
var (
	sevenTVGlobalSetURL = "https://7tv.io/v3/emote-sets/global"
	sevenTVUserURLBase  = "https://7tv.io/v3/users/twitch/"
)

const (
	sevenTVEmoteURLBase = "https://cdn.7tv.app/emote/"
	sevenTVEmoteSize    = "/2x.webp"

	sevenTVRequestTimeout  = 10 * time.Second
	sevenTVRefreshInterval = 10 * time.Minute
	sevenTVMaxBodyBytes    = 8 << 20 // a large channel set is ~1 MB of JSON
)

// errSevenTVNotFound is a 404 from 7TV. For the channel lookup it just means
// the channel has no 7TV account, and only the global set applies.
var errSevenTVNotFound = errors.New("not found on 7TV")

// SevenTVEmotes is the name -> emote lookup of the channel's 7TV emote set
// plus the 7TV global set. Channel emotes win on a name clash. Safe for
// concurrent use: chat events read it while a refresh replaces it.
type SevenTVEmotes struct {
	httpClient *http.Client

	mutex  sync.RWMutex
	byName map[string]Emote
}

func NewSevenTVEmotes() *SevenTVEmotes {
	return &SevenTVEmotes{
		httpClient: &http.Client{Timeout: sevenTVRequestTimeout},
		byName:     make(map[string]Emote),
	}
}

// Lookup finds a 7TV emote by its exact (case-sensitive) name.
func (emotes *SevenTVEmotes) Lookup(word string) (Emote, bool) {
	emotes.mutex.RLock()
	defer emotes.mutex.RUnlock()
	emote, found := emotes.byName[word]
	return emote, found
}

// KeepFresh loads the sets now and again every sevenTVRefreshInterval until
// ctx ends, so emotes the streamer adds on 7TV show up without a restart.
func (emotes *SevenTVEmotes) KeepFresh(ctx context.Context, twitchUserID string) {
	ticker := time.NewTicker(sevenTVRefreshInterval)
	defer ticker.Stop()
	for {
		if err := emotes.refresh(ctx, twitchUserID); err != nil && ctx.Err() == nil {
			log.Printf("7tv: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// refresh replaces the lookup with freshly fetched sets. When the global set
// fails the old lookup is kept; a missing 7TV channel account is normal.
func (emotes *SevenTVEmotes) refresh(ctx context.Context, twitchUserID string) error {
	var globalSet sevenTVEmoteSet
	if err := emotes.fetchJSON(ctx, sevenTVGlobalSetURL, &globalSet); err != nil {
		return fmt.Errorf("loading global emotes: %w", err)
	}

	var user sevenTVUser
	if twitchUserID != "" {
		userErr := emotes.fetchJSON(ctx, sevenTVUserURLBase+twitchUserID, &user)
		if userErr != nil && !errors.Is(userErr, errSevenTVNotFound) {
			return fmt.Errorf("loading channel emotes: %w", userErr)
		}
	}

	byName := make(map[string]Emote)
	addEmotes(byName, globalSet.Emotes)
	addEmotes(byName, user.EmoteSet.Emotes) // channel overrides global
	emotes.mutex.Lock()
	emotes.byName = byName
	emotes.mutex.Unlock()

	log.Printf("7tv: loaded %d emotes (%d global, %d channel)", len(byName), len(globalSet.Emotes), len(user.EmoteSet.Emotes))
	return nil
}

type sevenTVEmoteSet struct {
	Emotes []sevenTVEmote `json:"emotes"`
}

type sevenTVEmote struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type sevenTVUser struct {
	EmoteSet sevenTVEmoteSet `json:"emote_set"`
}

func addEmotes(byName map[string]Emote, emotes []sevenTVEmote) {
	for _, emote := range emotes {
		if emote.Name == "" || !emoteIDPattern.MatchString(emote.ID) {
			continue
		}
		byName[emote.Name] = Emote{Name: emote.Name, URL: sevenTVEmoteURLBase + emote.ID + sevenTVEmoteSize}
	}
}

func (emotes *SevenTVEmotes) fetchJSON(ctx context.Context, url string, target any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	response, err := emotes.httpClient.Do(request)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			log.Printf("7tv: closing response: %v", closeErr)
		}
	}()

	if response.StatusCode == http.StatusNotFound {
		return errSevenTVNotFound
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", url, response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, sevenTVMaxBodyBytes)).Decode(target); err != nil {
		return fmt.Errorf("%s: decoding: %w", url, err)
	}
	return nil
}
