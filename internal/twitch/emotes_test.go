package twitch

import (
	"testing"

	eventsub "github.com/joeyak/go-twitch-eventsub/v3"
)

// channel.chat.message sample (trimmed from the Twitch EventSub reference):
// a Twitch emote, then a word that is a 7TV emote name.
const chatPayload = `{
	"broadcaster_user_id": "1337",
	"chatter_user_id": "4145994",
	"chatter_user_login": "viptest",
	"chatter_user_name": "viptest",
	"message_id": "cc106a89-1814-919d-454c-f4f2f970aae7",
	"message": {
		"text": "Hi chat Kappa catJAM",
		"fragments": [
			{ "type": "text", "text": "Hi chat ", "cheermote": null, "emote": null, "mention": null },
			{ "type": "emote", "text": "Kappa", "cheermote": null, "mention": null,
			  "emote": { "id": "25", "emote_set_id": "0", "owner_id": "0", "format": ["static"] } },
			{ "type": "text", "text": " catJAM", "cheermote": null, "emote": null, "mention": null }
		]
	},
	"message_type": "text"
}`

func sevenTVWith(emotes ...sevenTVEmote) *SevenTVEmotes {
	lookup := NewSevenTVEmotes()
	addEmotes(lookup.byName, emotes)
	return lookup
}

func TestLastEmotePrefersLaterSevenTVWord(t *testing.T) {
	message, err := parseChatMessage([]byte(chatPayload))
	if err != nil {
		t.Fatal(err)
	}
	sevenTV := sevenTVWith(sevenTVEmote{ID: "01GXKZ1N0R0006FWYB0F4Y7SV4", Name: "catJAM"})

	emote, ok := message.lastEmote(sevenTV)

	if !ok || emote.Name != "catJAM" || emote.URL != "https://cdn.7tv.app/emote/01GXKZ1N0R0006FWYB0F4Y7SV4/2x.webp" {
		t.Fatalf("lastEmote = %+v, %v; want catJAM from 7TV", emote, ok)
	}
}

func TestLastEmoteFallsBackToTwitchEmote(t *testing.T) {
	message, err := parseChatMessage([]byte(chatPayload))
	if err != nil {
		t.Fatal(err)
	}

	emote, ok := message.lastEmote(NewSevenTVEmotes()) // no 7TV emotes known

	if !ok || emote.Name != "Kappa" || emote.URL != TwitchEmoteURL("25") {
		t.Fatalf("lastEmote = %+v, %v; want Twitch Kappa", emote, ok)
	}
}

func TestLastEmoteRejectsCraftedIDs(t *testing.T) {
	message := chatMessage{}
	message.Message.Fragments = []chatFragment{{Type: "emote", Text: "x", Emote: &struct {
		ID string `json:"id"`
	}{ID: "../../evil?"}}}
	sevenTV := sevenTVWith(sevenTVEmote{ID: "bad/id", Name: "Evil"})

	if emote, ok := message.lastEmote(sevenTV); ok {
		t.Fatalf("accepted crafted emote %+v", emote)
	}
	if _, found := sevenTV.Lookup("Evil"); found {
		t.Fatal("7TV emote with a crafted ID was loaded")
	}
}

func TestChatEmoteUpdatesRidingPassenger(t *testing.T) {
	var delivered []TrainState
	controller := NewController(ControllerConfig{
		ContributorsPerCar: 2,
		MaxCars:            60,
		OnState:            func(state TrainState) { delivered = append(delivered, state) },
	})

	controller.handleRawEvent(eventsub.SubChannelHypeTrainBegin, `{"level":1,"top_contributions":[{"user_id":"4145994","user_name":"viptest"}]}`)
	controller.handleRawEvent(eventsub.SubChannelChatMessage, chatPayload)

	if len(delivered) != 2 {
		t.Fatalf("delivered %d states, want 2 (begin + emote update)", len(delivered))
	}
	rider := delivered[1].CarPassengers[0][0]
	if rider.Emote == nil || rider.Emote.Name != "Kappa" {
		t.Fatalf("rider = %+v, want Kappa emote", rider)
	}
}

func TestChatEmoteFromNonPassengerSendsNoUpdate(t *testing.T) {
	deliveries := 0
	controller := NewController(ControllerConfig{
		ContributorsPerCar: 2,
		MaxCars:            60,
		OnState:            func(TrainState) { deliveries++ },
	})

	controller.handleRawEvent(eventsub.SubChannelHypeTrainBegin, `{"level":1,"top_contributions":[{"user_id":"other","user_name":"Other"}]}`)
	controller.handleRawEvent(eventsub.SubChannelChatMessage, chatPayload)

	if deliveries != 1 {
		t.Fatalf("deliveries = %d, want 1 (begin only)", deliveries)
	}
	// The emote is still remembered for when the chatter joins the train.
	if _, remembered := controller.lastEmotes["4145994"]; !remembered {
		t.Fatal("emote of a non-passenger was not remembered")
	}
}
