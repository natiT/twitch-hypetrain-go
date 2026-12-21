package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
)

// DefaultPort is the local HTTP port the setup page and overlay are served on.
const DefaultPort = 7171

// DefaultCarGapXPx is the horizontal gap between two cars for a fresh body slot.
const DefaultCarGapXPx = 10

// DefaultContributorsPerCar is how many distinct hype train contributors ride in
// one car before the chain grows by another car. Their names are drawn on a
// plate above that car.
const DefaultContributorsPerCar = 2

// MaxBodyImages is how many body image slots exist. The streamer picks how
// many of them are in use (BodyCount) on the setup page; body car i uses body
// slot (i % BodyCount).
const MaxBodyImages = 10

// DefaultBodyCount is the number of body slots in use for a fresh config and
// for config files written before BodyCount existed.
const DefaultBodyCount = 5

// configFilePermissions keeps other users from reading the stored Twitch
// tokens. Windows ignores the UNIX mode bits; there the file inherits the
// ACL of its directory.
const configFilePermissions os.FileMode = 0600

// BodySlot is one entry in the cycled body-image pool: its image plus its own
// spacing, because different images carry different transparent padding.
// GapXPx is the horizontal gap to the car on its right; OffsetYPx is a
// vertical nudge. Both may be negative to overlap transparent borders.
type BodySlot struct {
	ImagePath string     `json:"image_path"`
	GapXPx    int        `json:"gap_x_px"`
	OffsetYPx int        `json:"offset_y_px"`
	Names     NameLayout `json:"names"`
}

// Config is everything persisted in config.json: the port, the Twitch
// authorization, and the per-slot images and spacing.
type Config struct {
	Port int `json:"port"`
	// TwitchClientID is the client ID of the Twitch app each streamer
	// registers themselves and enters on the setup page. Empty means the
	// Twitch integration stays off.
	TwitchClientID string `json:"twitch_client_id"`
	// TwitchAccessToken / TwitchRefreshToken are the user access token obtained
	// through the Device Code Flow on the setup page. TwitchUserID / TwitchLogin
	// are the authorizing user, cached so the setup page can show who is
	// connected before the token is re-validated on startup.
	TwitchAccessToken  string     `json:"twitch_access_token"`
	TwitchRefreshToken string     `json:"twitch_refresh_token"`
	TwitchUserID       string     `json:"twitch_user_id"`
	TwitchLogin        string     `json:"twitch_login"`
	LeadImagePath      string     `json:"lead_image_path"`
	LeadOffsetYPx      int        `json:"lead_offset_y_px"`
	LeadNames          NameLayout `json:"lead_names"`
	LeadRiders         int        `json:"lead_riders"` // 1..DefaultContributorsPerCar
	BodyCount          int        `json:"body_count"`  // body slots in use, 1..MaxBodyImages
	IdleMotion         bool       `json:"idle_motion"` // cars wobble gently while the train is shown
	BodySlots          []BodySlot `json:"body_slots"`
}

// Default returns the config used when no config file exists yet.
func Default() *Config {
	return &Config{
		Port:      DefaultPort,
		LeadNames: DefaultNameLayout(),

		LeadRiders: DefaultContributorsPerCar,
		BodyCount:  DefaultBodyCount,
		BodySlots:  defaultBodySlots(),
	}
}

func defaultBodySlots() []BodySlot {
	slots := make([]BodySlot, MaxBodyImages)
	for index := range slots {
		slots[index].GapXPx = DefaultCarGapXPx
		slots[index].Names = DefaultNameLayout()
	}
	return slots
}

// normalize pads or trims BodySlots to exactly MaxBodyImages so callers can
// index it without bounds checks, and fills in name layouts missing from
// config files written before names could be placed.
func (c *Config) normalize() {
	for len(c.BodySlots) < MaxBodyImages {
		c.BodySlots = append(c.BodySlots, BodySlot{GapXPx: DefaultCarGapXPx, Names: DefaultNameLayout()})
	}
	c.BodySlots = c.BodySlots[:MaxBodyImages]

	if c.BodyCount == 0 {
		c.BodyCount = DefaultBodyCount
	}
	c.BodyCount = clamp(c.BodyCount, 1, MaxBodyImages)

	if c.LeadRiders == 0 {
		c.LeadRiders = DefaultContributorsPerCar
	}
	c.LeadRiders = clamp(c.LeadRiders, 1, DefaultContributorsPerCar)

	c.LeadNames.Normalize()
	for index := range c.BodySlots {
		c.BodySlots[index].Names.Normalize()
	}
}

// Load reads the config file. A missing file yields defaults. A corrupt file
// falls back to the .bak copy (with a loud log) rather than silently starting
// from defaults and losing the operator's settings.
func Load(path string) (*Config, error) {
	loadedConfig, readErr := readConfigFile(path)
	if errors.Is(readErr, fs.ErrNotExist) {
		return Default(), nil
	}
	if readErr != nil {
		backupConfig, backupErr := readConfigFile(path + ".bak")
		if backupErr != nil {
			return nil, fmt.Errorf("config %s unreadable (%v); backup also unusable: %w", path, readErr, backupErr)
		}
		log.Printf("WARNING: config %s unreadable (%v); loaded backup %s.bak instead", path, readErr, path)
		return backupConfig, nil
	}
	return loadedConfig, nil
}

func readConfigFile(path string) (*Config, error) {
	fileBytes, readErr := os.ReadFile(path)
	if readErr != nil {
		return nil, readErr
	}
	var loadedConfig Config
	if unmarshalErr := json.Unmarshal(fileBytes, &loadedConfig); unmarshalErr != nil {
		return nil, fmt.Errorf("parsing config %s: %w", path, unmarshalErr)
	}
	loadedConfig.normalize()
	return &loadedConfig, nil
}

// Save writes the config atomically: write a temp file, move the current file
// aside to .bak, then rename the temp file into place. A crash mid-write can
// lose at most the newest change, never leave a truncated config.
func Save(path string, cfg *Config) error {
	fileBytes, marshalErr := json.MarshalIndent(cfg, "", "  ")
	if marshalErr != nil {
		return fmt.Errorf("encoding config error: %w", marshalErr)
	}

	tempPath := path + ".tmp"
	if writeErr := os.WriteFile(tempPath, fileBytes, configFilePermissions); writeErr != nil {
		return fmt.Errorf("error writing config %s : %w", tempPath, writeErr)
	}

	// Windows os.Rename fails if the target exists, so clear the old .bak and
	// move the current file out of the way before the final rename.
	if _, statErr := os.Stat(path); statErr == nil {
		removeErr := os.Remove(path + ".bak")
		if removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			return fmt.Errorf("error removing old backup %s.bak : %w", path, removeErr)
		}
		if backupErr := os.Rename(path, path+".bak"); backupErr != nil {
			return fmt.Errorf("error backing up config %s : %w", path, backupErr)
		}
	}

	if renameErr := os.Rename(tempPath, path); renameErr != nil {
		return fmt.Errorf("error replacing config %s : %w", path, renameErr)
	}
	return nil
}
