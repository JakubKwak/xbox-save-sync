package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadFromFileValid(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ConfigFileName)

	content := `{
  "xenia_save_dir": "/saves/xenia",
  "games": [
    {
      "id": "unleashed-recomp",
      "name": "Sonic Unleashed Recompiled",
      "path": "/saves/unleashed"
    }
  ]
}`
	if err := os.WriteFile(cfgPath, []byte(content), 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := LoadFromFile(cfgPath, "")
	if err != nil {
		t.Fatalf("LoadFromFile failed: %v", err)
	}

	if cfg.XeniaSaveDir != filepath.Clean("/saves/xenia") {
		t.Errorf("XeniaSaveDir = %q, want %q", cfg.XeniaSaveDir, filepath.Clean("/saves/xenia"))
	}
	if len(cfg.Games) != 1 {
		t.Fatalf("expected 1 game, got %d", len(cfg.Games))
	}
	if cfg.Games[0].ID != "unleashed-recomp" || cfg.Games[0].Name != "Sonic Unleashed Recompiled" {
		t.Errorf("unexpected game config: %+v", cfg.Games[0])
	}
	if cfg.Games[0].Path != filepath.Clean("/saves/unleashed") {
		t.Errorf("game path = %q, want %q", cfg.Games[0].Path, filepath.Clean("/saves/unleashed"))
	}

	wantMeta := filepath.Join(dir, "meta.json")
	if cfg.MetaPath() != wantMeta {
		t.Errorf("MetaPath() = %q, want %q", cfg.MetaPath(), wantMeta)
	}
}

func TestLoadFromFileCustomGamesOnlyAndEnvFallback(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ConfigFileName)

	content := `{
  "games": [
    {
      "id": "unleashed-recomp",
      "path": "/saves/unleashed"
    }
  ]
}`
	if err := os.WriteFile(cfgPath, []byte(content), 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	// Without env SAVE_DIR: XeniaSaveDir remains empty, custom games still valid
	cfg, err := LoadFromFile(cfgPath, "")
	if err != nil {
		t.Fatalf("LoadFromFile failed: %v", err)
	}
	if cfg.XeniaSaveDir != "" {
		t.Errorf("expected empty XeniaSaveDir, got %q", cfg.XeniaSaveDir)
	}

	// With env SAVE_DIR: falls back to SAVE_DIR when omitted in config.json
	cfgWithEnv, err := LoadFromFile(cfgPath, "/env/xenia")
	if err != nil {
		t.Fatalf("LoadFromFile with env fallback failed: %v", err)
	}
	if cfgWithEnv.XeniaSaveDir != filepath.Clean("/env/xenia") {
		t.Errorf("XeniaSaveDir = %q, want %q", cfgWithEnv.XeniaSaveDir, filepath.Clean("/env/xenia"))
	}
}

func TestLoadFromFileValidationErrors(t *testing.T) {
	testCases := []struct {
		name    string
		json    string
		wantErr string
	}{
		{
			name:    "empty config",
			json:    `{}`,
			wantErr: "no save directories configured",
		},
		{
			name:    "missing id",
			json:    `{"games": [{"path": "/a"}]}`,
			wantErr: "game id is required",
		},
		{
			name:    "path traversal id",
			json:    `{"games": [{"id": "../bad", "path": "/a"}]}`,
			wantErr: "invalid game id",
		},
		{
			name:    "slash in id",
			json:    `{"games": [{"id": "a/b", "path": "/a"}]}`,
			wantErr: "invalid game id",
		},
		{
			name:    "reserved meta id",
			json:    `{"games": [{"id": "meta", "path": "/a"}]}`,
			wantErr: "reserved name",
		},
		{
			name:    "duplicate id case insensitive",
			json:    `{"games": [{"id": "Unleashed", "path": "/a"}, {"id": "unleashed", "path": "/b"}]}`,
			wantErr: "duplicate game id",
		},
		{
			name:    "missing path",
			json:    `{"games": [{"id": "unleashed"}]}`,
			wantErr: "path is required",
		},
		{
			name:    "invalid json",
			json:    `{not valid`,
			wantErr: "parsing config file",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cfgPath := filepath.Join(dir, ConfigFileName)
			if err := os.WriteFile(cfgPath, []byte(tc.json), 0644); err != nil {
				t.Fatalf("write config: %v", err)
			}
			_, err := LoadFromFile(cfgPath, "")
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestExpandPath(t *testing.T) {
	t.Setenv("TEST_SAVE_ROOT", "/custom/root")

	gotWin := ExpandPath("%TEST_SAVE_ROOT%/Unleashed/save")
	want := filepath.Clean("/custom/root/Unleashed/save")
	if gotWin != want {
		t.Errorf("ExpandPath(%%VAR%%) = %q, want %q", gotWin, want)
	}

	gotPosix := ExpandPath("$TEST_SAVE_ROOT/Unleashed/save")
	if gotPosix != want {
		t.Errorf("ExpandPath($VAR) = %q, want %q", gotPosix, want)
	}

	gotBraced := ExpandPath("${TEST_SAVE_ROOT}/Unleashed/save")
	if gotBraced != want {
		t.Errorf("ExpandPath(${VAR}) = %q, want %q", gotBraced, want)
	}

	home, err := os.UserHomeDir()
	if err == nil {
		gotTilde := ExpandPath("~/Games/Unleashed")
		wantTilde := filepath.Join(home, "Games", "Unleashed")
		if gotTilde != wantTilde {
			t.Errorf("ExpandPath(~) = %q, want %q", gotTilde, wantTilde)
		}
	}
}
