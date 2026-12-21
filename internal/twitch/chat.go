package twitch

import "log"

// handleChatMessage remembers the chatter's last emote. When the chatter is
// riding the running train, the overlay gets the updated state right away.
func (controller *Controller) handleChatMessage(rawPayload []byte) {
	message, err := parseChatMessage(rawPayload)
	if err != nil {
		log.Printf("twitch: %v", err)
		return
	}
	emote, hasEmote := message.lastEmote(controller.sevenTV)
	if !hasEmote || message.ChatterUserID == "" {
		return
	}

	controller.mu.Lock()
	controller.rememberEmoteLocked(message.ChatterUserID, emote)
	ridesTrain := controller.lastState.Running && isPassenger(controller.lastState, message.ChatterUserID)
	var state TrainState
	if ridesTrain {
		state = controller.withEmotesLocked(controller.lastState)
		controller.lastState = state
	}
	controller.mu.Unlock()

	if ridesTrain {
		controller.onState(state)
	}
}

// rememberEmoteLocked stores the chatter's emote, evicting an arbitrary other
// chatter when the memory is full. The caller must hold controller.mu.
func (controller *Controller) rememberEmoteLocked(userID string, emote Emote) {
	_, known := controller.lastEmotes[userID]
	if !known && len(controller.lastEmotes) >= maxRememberedChatters {
		for evictedID := range controller.lastEmotes {
			delete(controller.lastEmotes, evictedID)
			break
		}
	}
	controller.lastEmotes[userID] = emote
}

// withEmotesLocked returns a copy of state with every passenger's last known
// emote filled in. The caller must hold controller.mu.
func (controller *Controller) withEmotesLocked(state TrainState) TrainState {
	cars := make([][]Passenger, len(state.CarPassengers))
	for carIndex, passengers := range state.CarPassengers {
		cars[carIndex] = make([]Passenger, len(passengers))
		for seat, passenger := range passengers {
			if emote, found := controller.lastEmotes[passenger.UserID]; found {
				passenger.Emote = &emote
			}
			cars[carIndex][seat] = passenger
		}
	}
	state.CarPassengers = cars
	return state
}

func isPassenger(state TrainState, userID string) bool {
	for _, passengers := range state.CarPassengers {
		for _, passenger := range passengers {
			if passenger.UserID == userID {
				return true
			}
		}
	}
	return false
}
