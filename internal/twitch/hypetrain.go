package twitch

import (
	"encoding/json"
	"fmt"

	eventsub "github.com/joeyak/go-twitch-eventsub/v3"
)

// Phase is which of the three hype train lifecycle events produced an update.
type Phase int

const (
	PhaseBegin Phase = iota
	PhaseProgress
	PhaseEnd
)

// hypeTrainSubscriptions are the EventSub subscription types this package
// listens to. All three are requested at version 2 (version 1 was withdrawn by
// Twitch on 2026-01-15).
var hypeTrainSubscriptions = map[eventsub.EventSubscription]Phase{
	eventsub.SubChannelHypeTrainBegin:    PhaseBegin,
	eventsub.SubChannelHypeTrainProgress: PhaseProgress,
	eventsub.SubChannelHypeTrainEnd:      PhaseEnd,
}

const (
	hypeTrainSubscriptionVersion     = "2" // the only version Twitch serves
	mockHypeTrainSubscriptionVersion = "1" // all the Twitch CLI mock server supports
)

// Contribution is one contributor's entry in a hype train event's
// top_contributions list. Twitch only reports the top few, not every
// contributor, so the tracker's contributor set is necessarily a lower bound.
type Contribution struct {
	UserID   string `json:"user_id"`
	UserName string `json:"user_name"`
	Type     string `json:"type"`
	Total    int    `json:"total"`
}

// HypeEvent is the subset of a channel.hype_train.* v2 payload the overlay
// needs.
type HypeEvent struct {
	Phase            Phase
	Level            int
	Total            int
	Progress         int
	Goal             int
	IsSharedTrain    bool
	TopContributions []Contribution
}

type rawHypeEvent struct {
	Level            int            `json:"level"`
	Total            int            `json:"total"`
	Progress         int            `json:"progress"`
	Goal             int            `json:"goal"`
	IsSharedTrain    bool           `json:"is_shared_train"`
	TopContributions []Contribution `json:"top_contributions"`
}

// parseHypeEvent decodes a raw EventSub notification payload for one of the
// hype train subscription types.
func parseHypeEvent(subscriptionType eventsub.EventSubscription, rawPayload []byte) (HypeEvent, error) {
	phase, isHypeTrain := hypeTrainSubscriptions[subscriptionType]
	if !isHypeTrain {
		return HypeEvent{}, fmt.Errorf("not a hype train subscription type: %s", subscriptionType)
	}

	var decoded rawHypeEvent
	if err := json.Unmarshal(rawPayload, &decoded); err != nil {
		return HypeEvent{}, fmt.Errorf("decoding %s payload: %w", subscriptionType, err)
	}

	return HypeEvent{
		Phase:            phase,
		Level:            decoded.Level,
		Total:            decoded.Total,
		Progress:         decoded.Progress,
		Goal:             decoded.Goal,
		IsSharedTrain:    decoded.IsSharedTrain,
		TopContributions: decoded.TopContributions,
	}, nil
}

// TrainState is the overlay-facing result of applying a hype train event.
// CarCount is the number of body cars behind the lead car; the lead car is
// always present while running and carries the starter. CarPassengers holds
// the riders per car: index 0 is the lead car, index i is body car i.
type TrainState struct {
	Running       bool
	CarCount      int
	Level         int
	StarterName   string
	CarPassengers [][]Passenger
}

// Passenger is one contributor riding a car. Emote is the last emote they
// wrote in chat, nil until they write one.
type Passenger struct {
	UserID string
	Name   string
	Emote  *Emote
}

// TrainTracker turns the stream of hype train events into a running/car-count
// state. It accumulates distinct contributor IDs across an active train. The
// lead car holds the first group of contributors (including the starter), and
// each further group of contributorsPerCar contributors adds one body car.
type TrainTracker struct {
	contributorsPerCar int
	leadSeats          int // riders on the lead car, may differ from body cars
	maxCars            int

	running          bool
	level            int
	starterName      string
	contributorOrder []string          // user IDs in order of first appearance
	contributorNames map[string]string // user ID -> display name
}

func NewTrainTracker(contributorsPerCar int, maxCars int) *TrainTracker {
	if contributorsPerCar < 1 {
		contributorsPerCar = 1
	}
	if maxCars < 1 {
		maxCars = 1
	}
	return &TrainTracker{
		contributorsPerCar: contributorsPerCar,
		leadSeats:          contributorsPerCar,
		maxCars:            maxCars,
		contributorNames:   make(map[string]string),
	}
}

// SetLeadSeats changes how many riders the lead car holds, from the next event
// on. Values below 1 are ignored.
func (tracker *TrainTracker) SetLeadSeats(seats int) {
	if seats >= 1 {
		tracker.leadSeats = seats
	}
}

// carIndexOf is the car the contributor at this position of appearance rides
// in; 0 is the lead car.
func (tracker *TrainTracker) carIndexOf(position int) int {
	if position < tracker.leadSeats {
		return 0
	}
	return 1 + (position-tracker.leadSeats)/tracker.contributorsPerCar
}

// Apply folds one hype train event into the tracker and returns the new state.
func (tracker *TrainTracker) Apply(event HypeEvent) TrainState {
	switch event.Phase {
	case PhaseBegin:
		tracker.contributorOrder = nil
		tracker.contributorNames = make(map[string]string)
		tracker.running = true
		tracker.starterName = starterName(event.TopContributions)
	case PhaseProgress:
		tracker.running = true
	case PhaseEnd:
		tracker.running = false
	}

	for _, contribution := range event.TopContributions {
		tracker.addContributor(contribution)
	}
	if event.Level > 0 {
		tracker.level = event.Level
	}

	carCount := tracker.bodyCarCount()
	return TrainState{
		Running:       tracker.running,
		CarCount:      carCount,
		Level:         tracker.level,
		StarterName:   tracker.starterName,
		CarPassengers: tracker.carPassengers(carCount + 1),
	}
}

// addContributor records a contributor on first sight. A later event may fill
// in a display name that an earlier one lacked.
func (tracker *TrainTracker) addContributor(contribution Contribution) {
	if contribution.UserID == "" {
		return
	}
	knownName, known := tracker.contributorNames[contribution.UserID]
	if !known {
		tracker.contributorOrder = append(tracker.contributorOrder, contribution.UserID)
	}
	if !known || knownName == "" {
		tracker.contributorNames[contribution.UserID] = contribution.UserName
	}
}

// carPassengers groups contributors into cars, in order of appearance, for
// carTotal cars (lead car included). Contributors beyond
// the capped car count get no seat. Emotes are filled in by the Controller.
func (tracker *TrainTracker) carPassengers(carTotal int) [][]Passenger {
	cars := make([][]Passenger, carTotal)
	for position, userID := range tracker.contributorOrder {
		carIndex := tracker.carIndexOf(position)
		if carIndex >= carTotal {
			break
		}
		name := tracker.contributorNames[userID]
		if name == "" {
			continue
		}
		cars[carIndex] = append(cars[carIndex], Passenger{UserID: userID, Name: name})
	}
	return cars
}

// bodyCarCount is the number of cars behind the lead car: the car of the last
// contributor, capped at maxCars.
func (tracker *TrainTracker) bodyCarCount() int {
	contributorCount := len(tracker.contributorOrder)
	if contributorCount == 0 {
		return 0
	}
	return min(tracker.carIndexOf(contributorCount-1), tracker.maxCars)
}

// starterName is the display name of the top contributor at the moment the
// train began, or "" when the begin event carried no contributions.
func starterName(topContributions []Contribution) string {
	if len(topContributions) == 0 {
		return ""
	}
	return topContributions[0].UserName
}
