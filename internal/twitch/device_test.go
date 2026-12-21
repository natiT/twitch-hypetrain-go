package twitch

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

const testPollInterval = 5 * time.Second

func TestDeviceAuthSlowsDownThenStoresApprovedToken(t *testing.T) {
	outsideMockMode(t)
	synctest.Test(t, func(t *testing.T) {
		auth := newFakeAuth()
		auth.prompt = DevicePrompt{UserCode: "ABCD", ExpiresInSec: 1800, IntervalSec: int(testPollInterval / time.Second)}
		auth.pollSteps = []pollStep{
			{outcome: PollPending},
			{outcome: PollSlowDown},
			{outcome: PollPending},
			{outcome: PollApproved, token: TokenSet{AccessToken: "new", RefreshToken: "r"}},
		}
		recorder := &persistRecorder{}
		controller := newTestController(auth, TokenSet{}, recorder)
		started := time.Now()

		if _, err := controller.StartDeviceAuth(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()

		// 5 s, 10 s, then slow_down adds 5 s: 20 s, 30 s.
		wantOffsets := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 30 * time.Second}
		auth.mutex.Lock()
		pollTimes := append([]time.Time(nil), auth.pollTimes...)
		auth.mutex.Unlock()
		if len(pollTimes) != len(wantOffsets) {
			t.Fatalf("polled %d times, want %d", len(pollTimes), len(wantOffsets))
		}
		for index, pollTime := range pollTimes {
			if offset := pollTime.Sub(started); offset != wantOffsets[index] {
				t.Errorf("poll %d at %v, want %v", index+1, offset, wantOffsets[index])
			}
		}

		if stored, saved := recorder.last(); !saved || stored.AccessToken != "new" {
			t.Errorf("persisted %+v, want the approved token", stored)
		}
		select {
		case <-controller.restart:
		default:
			t.Error("no reconnect signalled after approval")
		}
	})
}

func TestDeviceAuthReportsDenial(t *testing.T) {
	outsideMockMode(t)
	synctest.Test(t, func(t *testing.T) {
		auth := newFakeAuth()
		auth.prompt = DevicePrompt{ExpiresInSec: 1800, IntervalSec: int(testPollInterval / time.Second)}
		auth.pollSteps = []pollStep{{err: errors.New("device authorization failed: access_denied")}}
		recorder := &persistRecorder{}
		controller := newTestController(auth, TokenSet{}, recorder)

		if _, err := controller.StartDeviceAuth(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(testPollInterval)
		synctest.Wait()

		if state := controller.Status().State; state != StateError {
			t.Errorf("state = %q, want %q", state, StateError)
		}
		if _, saved := recorder.last(); saved {
			t.Error("a token was persisted although the streamer denied access")
		}
	})
}

func TestDeviceAuthTimesOut(t *testing.T) {
	outsideMockMode(t)
	synctest.Test(t, func(t *testing.T) {
		auth := newFakeAuth() // never approves
		const lifetimeSeconds = 60
		auth.prompt = DevicePrompt{ExpiresInSec: lifetimeSeconds, IntervalSec: int(testPollInterval / time.Second)}
		controller := newTestController(auth, TokenSet{}, &persistRecorder{})

		if _, err := controller.StartDeviceAuth(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(lifetimeSeconds*time.Second + time.Second)
		synctest.Wait()

		status := controller.Status()
		if status.State != StateError || status.Detail != "authorization timed out; try again" {
			t.Errorf("status = %+v, want the timeout error", status)
		}
	})
}

func TestLogoutRevokesAndClearsTokens(t *testing.T) {
	outsideMockMode(t)
	auth := newFakeAuth()
	recorder := &persistRecorder{}
	controller := newTestController(auth, TokenSet{AccessToken: "tok", RefreshToken: "r", Login: "streamer"}, recorder)

	controller.Logout()

	if len(auth.revoked) != 1 || auth.revoked[0] != "tok" {
		t.Errorf("revoked %v, want [tok]", auth.revoked)
	}
	if stored, saved := recorder.last(); !saved || !stored.isZero() {
		t.Errorf("persisted %+v, want cleared tokens", stored)
	}
	if state := controller.Status().State; state != StateUnauthenticated {
		t.Errorf("state = %q, want %q", state, StateUnauthenticated)
	}
}
