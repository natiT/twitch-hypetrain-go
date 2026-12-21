package twitch

import (
	"context"
	"errors"
	"log"
	"time"
)

const (
	minDevicePollInterval = 5 * time.Second
	deviceFlowFallbackTTL = 15 * time.Minute
	// slowDownStep is how much longer to wait after a "slow_down" answer
	// (RFC 8628 section 3.5).
	slowDownStep = 5 * time.Second
)

// StartDeviceAuth begins a Device Code Flow: it returns the prompt to show the
// streamer and starts a background poll that stores the token and reconnects
// once the streamer approves. A previous, still-pending attempt is abandoned.
func (controller *Controller) StartDeviceAuth() (DevicePrompt, error) {
	prompt, deviceCode, err := controller.auth.RequestDevicePrompt()
	if err != nil {
		return DevicePrompt{}, err
	}

	pollInterval := time.Duration(prompt.IntervalSec) * time.Second
	if pollInterval < minDevicePollInterval {
		pollInterval = minDevicePollInterval
	}
	timeout := time.Duration(prompt.ExpiresInSec) * time.Second
	if timeout <= 0 {
		timeout = deviceFlowFallbackTTL
	}

	controller.mu.Lock()
	if controller.deviceCancel != nil {
		controller.deviceCancel()
	}
	pollCtx, cancel := context.WithTimeout(context.Background(), timeout)
	controller.deviceCancel = cancel
	controller.mu.Unlock()

	controller.setStatus(Status{State: StateConnecting, Detail: "waiting for Twitch authorization"})
	go controller.pollDeviceToken(pollCtx, cancel, deviceCode, pollInterval)

	return prompt, nil
}

func (controller *Controller) pollDeviceToken(ctx context.Context, cancel context.CancelFunc, deviceCode string, interval time.Duration) {
	defer cancel()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			// Only report a timeout for the deadline; a manual cancel means a
			// newer authorization attempt has superseded this one.
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				controller.setStatus(Status{State: StateError, Detail: "authorization timed out; try again"})
			}
			return
		case <-ticker.C:
		}

		token, outcome, err := controller.auth.PollDeviceToken(deviceCode)
		if err == nil && outcome == PollSlowDown {
			interval += slowDownStep
			ticker.Reset(interval)
			continue
		}
		if err == nil && outcome == PollPending {
			continue
		}
		if err != nil {
			controller.setStatus(Status{State: StateError, Detail: err.Error()})
			log.Printf("twitch: %v", err)
			return
		}

		controller.storeTokens(token)
		controller.setStatus(Status{State: StateConnecting, Detail: "authorized; connecting"})
		controller.signalRestart()
		return
	}
}

// Logout revokes and clears the stored token and drops the connection.
func (controller *Controller) Logout() {
	controller.mu.Lock()
	if controller.deviceCancel != nil {
		controller.deviceCancel()
		controller.deviceCancel = nil
	}
	previous := controller.tokens
	controller.mu.Unlock()

	controller.auth.Revoke(previous.AccessToken)
	controller.storeTokens(TokenSet{})
	controller.setStatus(Status{State: StateUnauthenticated, Detail: "logged out"})
	controller.signalRestart()
}
