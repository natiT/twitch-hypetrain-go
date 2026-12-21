package twitch

import (
	"testing"

	eventsub "github.com/joeyak/go-twitch-eventsub/v3"
)

// channel.hype_train.progress v2 sample payload (trimmed from the Twitch
// EventSub reference), with two top contributors.
const progressPayloadV2 = `{
	"id": "abc123",
	"broadcaster_user_id": "1337",
	"broadcaster_user_login": "cool_user",
	"broadcaster_user_name": "Cool_User",
	"level": 3,
	"total": 700,
	"progress": 200,
	"goal": 1000,
	"top_contributions": [
		{ "user_id": "111", "user_login": "pogchamp", "user_name": "PogChamp", "type": "bits", "total": 200 },
		{ "user_id": "222", "user_login": "kappa", "user_name": "Kappa", "type": "subscription", "total": 500 }
	],
	"is_shared_train": false,
	"started_at": "2020-07-15T17:16:03.17106713Z",
	"expires_at": "2020-07-15T17:16:11.17106713Z"
}`

func TestParseHypeEventProgress(t *testing.T) {
	event, err := parseHypeEvent(eventsub.SubChannelHypeTrainProgress, []byte(progressPayloadV2))
	if err != nil {
		t.Fatalf("parseHypeEvent: %v", err)
	}

	if event.Phase != PhaseProgress {
		t.Errorf("Phase = %v, want PhaseProgress", event.Phase)
	}
	if event.Level != 3 || event.Total != 700 || event.Progress != 200 || event.Goal != 1000 {
		t.Errorf("numeric fields wrong: %+v", event)
	}
	if len(event.TopContributions) != 2 {
		t.Fatalf("TopContributions = %d, want 2", len(event.TopContributions))
	}
	if event.TopContributions[0].UserID != "111" || event.TopContributions[1].Type != "subscription" {
		t.Errorf("contribution content wrong: %+v", event.TopContributions)
	}
}

func TestParseHypeEventRejectsOtherSubscription(t *testing.T) {
	if _, err := parseHypeEvent(eventsub.SubStreamOnline, []byte(`{}`)); err == nil {
		t.Fatal("expected error for a non-hype-train subscription type")
	}
}

func TestTrainTrackerGrowsBodyCarsBeyondTheLeadCar(t *testing.T) {
	tracker := NewTrainTracker(2, 60)

	// Begin with one contributor: only the lead car, no body cars.
	beginState := tracker.Apply(HypeEvent{
		Phase:            PhaseBegin,
		Level:            1,
		TopContributions: []Contribution{{UserID: "a", UserName: "Ann"}},
	})
	if !beginState.Running || beginState.CarCount != 0 {
		t.Fatalf("after begin: %+v, want running with 0 body cars", beginState)
	}
	if beginState.StarterName != "Ann" {
		t.Fatalf("StarterName = %q, want %q", beginState.StarterName, "Ann")
	}

	// A second contributor fills the lead car; still no body car.
	twoState := tracker.Apply(HypeEvent{
		Phase:            PhaseProgress,
		Level:            2,
		TopContributions: []Contribution{{UserID: "a"}, {UserID: "b"}},
	})
	if twoState.CarCount != 0 {
		t.Fatalf("two contributors: CarCount = %d, want 0", twoState.CarCount)
	}

	// The third contributor opens the first body car.
	threeState := tracker.Apply(HypeEvent{
		Phase:            PhaseProgress,
		Level:            2,
		TopContributions: []Contribution{{UserID: "c"}},
	})
	if threeState.CarCount != 1 {
		t.Fatalf("three contributors: CarCount = %d, want 1", threeState.CarCount)
	}
	if threeState.Level != 2 {
		t.Errorf("Level = %d, want 2", threeState.Level)
	}
}

func TestTrainTrackerResetsOnNextBegin(t *testing.T) {
	tracker := NewTrainTracker(2, 60)
	tracker.Apply(HypeEvent{Phase: PhaseBegin, TopContributions: []Contribution{
		{UserID: "a", UserName: "Ann"}, {UserID: "b"}, {UserID: "c"},
	}})

	endState := tracker.Apply(HypeEvent{Phase: PhaseEnd})
	if endState.Running {
		t.Errorf("after end: still running")
	}

	// A brand-new train starts its contributor count and starter from scratch.
	begin := tracker.Apply(HypeEvent{Phase: PhaseBegin, TopContributions: []Contribution{
		{UserID: "z", UserName: "Zed"},
	}})
	if begin.CarCount != 0 {
		t.Fatalf("new train CarCount = %d, want 0", begin.CarCount)
	}
	if begin.StarterName != "Zed" {
		t.Fatalf("new train StarterName = %q, want %q", begin.StarterName, "Zed")
	}
}

func TestTrainTrackerCapsBodyCarsAtMax(t *testing.T) {
	tracker := NewTrainTracker(1, 3)
	contributions := make([]Contribution, 20)
	for index := range contributions {
		contributions[index] = Contribution{UserID: string(rune('a' + index))}
	}

	state := tracker.Apply(HypeEvent{Phase: PhaseBegin, TopContributions: contributions})
	if state.CarCount != 3 {
		t.Fatalf("CarCount = %d, want capped at 3", state.CarCount)
	}
}

func TestTrainTrackerSeatsPassengersPerCarInOrder(t *testing.T) {
	tracker := NewTrainTracker(2, 60)
	tracker.Apply(HypeEvent{Phase: PhaseBegin, TopContributions: []Contribution{
		{UserID: "a", UserName: "Ann"},
	}})
	state := tracker.Apply(HypeEvent{Phase: PhaseProgress, TopContributions: []Contribution{
		{UserID: "b", UserName: "Bob"}, {UserID: "a", UserName: "Ann"}, {UserID: "c", UserName: "Cid"},
	}})

	if len(state.CarPassengers) != 2 {
		t.Fatalf("CarPassengers = %v, want 2 cars", state.CarPassengers)
	}
	lead, firstBody := state.CarPassengers[0], state.CarPassengers[1]
	if len(lead) != 2 || lead[0].Name != "Ann" || lead[1].Name != "Bob" || lead[0].UserID != "a" {
		t.Errorf("lead car = %+v, want Ann(a), Bob", lead)
	}
	if len(firstBody) != 1 || firstBody[0].Name != "Cid" {
		t.Errorf("first body car = %+v, want [Cid]", firstBody)
	}
}

func TestLeadSeatsChangesCarGrouping(t *testing.T) {
	tracker := NewTrainTracker(2, 10)
	tracker.SetLeadSeats(1)
	state := tracker.Apply(HypeEvent{Phase: PhaseBegin, TopContributions: []Contribution{
		{UserID: "1", UserName: "a"}, {UserID: "2", UserName: "b"},
		{UserID: "3", UserName: "c"}, {UserID: "4", UserName: "d"},
	}})

	if state.CarCount != 2 {
		t.Fatalf("car count = %d, want 2", state.CarCount)
	}
	for car, want := range []int{1, 2, 1} {
		if got := len(state.CarPassengers[car]); got != want {
			t.Errorf("car %d riders = %d, want %d", car, got, want)
		}
	}
}
