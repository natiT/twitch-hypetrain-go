package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDefaultIsNormalized(t *testing.T) {
	cfg := Default()

	if cfg.Port != DefaultPort || cfg.BodyCount != DefaultBodyCount {
		t.Errorf("port %d, body count %d", cfg.Port, cfg.BodyCount)
	}
	if len(cfg.BodySlots) != MaxBodyImages {
		t.Fatalf("body slots = %d, want %d", len(cfg.BodySlots), MaxBodyImages)
	}
	if len(cfg.BodySlots[0].Names.Seats) != DefaultContributorsPerCar {
		t.Errorf("body seats = %d, want %d", len(cfg.BodySlots[0].Names.Seats), DefaultContributorsPerCar)
	}
}

func TestNormalizeRepairsOlderOrHandEditedFiles(t *testing.T) {
	tests := []struct {
		name          string
		input         Config
		wantBodyCount int
	}{
		{name: "file from before body count existed", input: Config{}, wantBodyCount: DefaultBodyCount},
		{name: "body count above the maximum", input: Config{BodyCount: 99}, wantBodyCount: MaxBodyImages},
		{name: "negative body count", input: Config{BodyCount: -3}, wantBodyCount: 1},
		{
			name:          "too many body slots",
			input:         Config{BodyCount: 2, BodySlots: make([]BodySlot, MaxBodyImages+4)},
			wantBodyCount: 2,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			cfg := testCase.input
			cfg.normalize()

			if cfg.BodyCount != testCase.wantBodyCount {
				t.Errorf("body count = %d, want %d", cfg.BodyCount, testCase.wantBodyCount)
			}
			if len(cfg.BodySlots) != MaxBodyImages {
				t.Errorf("body slots = %d, want %d", len(cfg.BodySlots), MaxBodyImages)
			}
			if len(cfg.LeadNames.Seats) != DefaultContributorsPerCar {
				t.Errorf("lead seats = %d, want %d", len(cfg.LeadNames.Seats), DefaultContributorsPerCar)
			}
		})
	}
}

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != DefaultPort {
		t.Errorf("port = %d, want default %d", cfg.Port, DefaultPort)
	}
}

func TestSaveThenLoadRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	saved := Default()
	saved.Port = 8123
	saved.IdleMotion = true
	saved.BodySlots[2].GapXPx = -40

	if err := Save(path, saved); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	if loaded.Port != 8123 || !loaded.IdleMotion || loaded.BodySlots[2].GapXPx != -40 {
		t.Errorf("loaded %+v differs from saved", loaded)
	}
}

func TestSaveKeepsBackupAndRestrictsPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	first := Default()
	first.Port = 1111
	second := Default()
	second.Port = 2222

	if err := Save(path, first); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, second); err != nil {
		t.Fatal(err)
	}

	backup, err := readConfigFile(path + ".bak")
	if err != nil {
		t.Fatalf("backup unreadable: %v", err)
	}
	if backup.Port != 1111 {
		t.Errorf("backup port = %d, want the previous save (1111)", backup.Port)
	}
	if _, statErr := os.Stat(path + ".tmp"); !os.IsNotExist(statErr) {
		t.Errorf("temp file left behind: %v", statErr)
	}
	if runtime.GOOS != "windows" {
		info, statErr := os.Stat(path)
		if statErr != nil {
			t.Fatal(statErr)
		}
		if info.Mode().Perm() != configFilePermissions {
			t.Errorf("mode = %v, want %v (the file holds Twitch tokens)", info.Mode().Perm(), configFilePermissions)
		}
	}
}

func TestLoadCorruptFileFallsBackToBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	good := Default()
	good.Port = 3333
	if err := Save(path, good); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, good); err != nil { // second save moves the first to .bak
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{ truncated"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)

	if err != nil {
		t.Fatalf("expected the backup to load, got %v", err)
	}
	if cfg.Port != 3333 {
		t.Errorf("port = %d, want 3333 from the backup", cfg.Port)
	}
}

func TestLoadFailsWhenFileAndBackupAreCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	for _, file := range []string{path, path + ".bak"} {
		if err := os.WriteFile(file, []byte("not json"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := Load(path); err == nil {
		t.Fatal("expected an error instead of silently starting from defaults")
	}
}
