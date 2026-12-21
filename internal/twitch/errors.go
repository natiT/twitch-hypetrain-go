package twitch

import (
	"errors"
	"fmt"
)

var (
	errRefreshedTokenInvalid = errors.New("refreshed token did not validate; re-authorize Twitch on the setup page")
	errMissingUserID         = errors.New("token has no associated user; re-authorize Twitch on the setup page")
	errMissingHypeTrainScope = errors.New("the Twitch login is missing the Hype Train permission; click Authorize Twitch again")
	errNoDeviceCode          = errors.New("requesting device code: Twitch returned no device code")
	errNoAccessToken         = errors.New("device authorization failed: Twitch returned no access token")
	errChatNotInMock         = errors.New("the Twitch CLI mock server has no chat events")
)

// errSubscribe wraps a failure to create one hype train EventSub subscription.
type errSubscribe struct {
	subscriptionType string
	cause            error
}

func (err errSubscribe) Error() string {
	return fmt.Sprintf("subscribing to %s: %v", err.subscriptionType, err.cause)
}

func (err errSubscribe) Unwrap() error {
	return err.cause
}
