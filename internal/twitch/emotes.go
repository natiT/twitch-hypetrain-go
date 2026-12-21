package twitch

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// ScopeUserReadChat lets EventSub deliver channel.chat.message for the
// authorizing streamer's own channel, which is how passengers' emotes are seen.
const ScopeUserReadChat = "user:read:chat"

const (
	twitchEmoteURLFormat = "https://static-cdn.jtvnw.net/emoticons/v2/%s/default/dark/2.0"
	chatSubscriptionVer  = "1"

	// maxRememberedChatters bounds the last-emote memory. Chatters beyond it
	// push out an arbitrary older entry; in practice a channel's active
	// chatters during one stream stay far below this.
	maxRememberedChatters = 5000
)

// emoteIDPattern accepts Twitch emote IDs ("25", "emotesv2_abc123") and 7TV
// IDs (ULIDs). Anything else is dropped so a crafted ID can never alter the
// CDN URL it is put into.
var emoteIDPattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

// Emote is one chat emote the overlay can draw.
type Emote struct {
	Name string
	URL  string
}

// TwitchEmoteURL is the CDN image of a Twitch emote; "default" serves the
// animated version when one exists.
func TwitchEmoteURL(emoteID string) string {
	return fmt.Sprintf(twitchEmoteURLFormat, emoteID)
}

// chatMessage is the subset of a channel.chat.message payload needed to find
// the chatter's last emote.
type chatMessage struct {
	ChatterUserID string `json:"chatter_user_id"`
	Message       struct {
		Fragments []chatFragment `json:"fragments"`
	} `json:"message"`
}

type chatFragment struct {
	Type  string `json:"type"` // "text", "emote", "cheermote", "mention"
	Text  string `json:"text"`
	Emote *struct {
		ID string `json:"id"`
	} `json:"emote"`
}

func parseChatMessage(rawPayload []byte) (chatMessage, error) {
	var message chatMessage
	if err := json.Unmarshal(rawPayload, &message); err != nil {
		return chatMessage{}, fmt.Errorf("decoding channel.chat.message payload: %w", err)
	}
	return message, nil
}

// lastEmote returns the last emote in the message: Twitch emotes come marked
// as emote fragments; 7TV emotes are plain words in text fragments that match
// a name in the loaded 7TV sets. ok is false when the message has none.
func (message chatMessage) lastEmote(sevenTV *SevenTVEmotes) (emote Emote, ok bool) {
	for _, fragment := range message.Message.Fragments {
		if found, isEmote := fragmentLastEmote(fragment, sevenTV); isEmote {
			emote, ok = found, true
		}
	}
	return emote, ok
}

func fragmentLastEmote(fragment chatFragment, sevenTV *SevenTVEmotes) (emote Emote, ok bool) {
	if fragment.Type == "emote" {
		if fragment.Emote == nil || !emoteIDPattern.MatchString(fragment.Emote.ID) {
			return Emote{}, false
		}
		return Emote{Name: fragment.Text, URL: TwitchEmoteURL(fragment.Emote.ID)}, true
	}
	if fragment.Type != "text" || sevenTV == nil {
		return Emote{}, false
	}
	for _, word := range strings.Fields(fragment.Text) {
		if found, isEmote := sevenTV.Lookup(word); isEmote {
			emote, ok = found, true
		}
	}
	return emote, ok
}
