package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const ConfigFileName = "config.json"

// GameConfig defines a custom / natively recompiled game whose saves live in a dedicated directory.
type GameConfig struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Path string `json:"path"`
}

// Config holds device-specific save locations loaded from config.json and/or environment variables.
type Config struct {
	XeniaSaveDir string       `json:"xenia_save_dir,omitempty"`
	Games        []GameConfig `json:"games,omitempty"`

	// ConfigDir is the directory containing config.json (or the fallback app directory).
	// Local meta.json is always stored in this directory.
	ConfigDir string `json:"-"`
}

// MetaPath returns the path where local sync metadata (meta.json) is stored.
func (c *Config) MetaPath() string {
	dir := c.ConfigDir
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "meta.json")
}

// Load searches for config.json in the current working directory first, then next to
// the executable. If no config.json is found, it falls back to envSaveDir (from SAVE_DIR)
// and stores meta.json in fallbackDir.
func Load(fallbackDir string, envSaveDir string) (*Config, string, error) {
	if fallbackDir == "" {
		fallbackDir = "."
	}

	// 1. Check current working directory
	if _, err := os.Stat(ConfigFileName); err == nil {
		absPath, err := filepath.Abs(ConfigFileName)
		if err != nil {
			absPath = ConfigFileName
		}
		cfg, err := LoadFromFile(absPath, envSaveDir)
		return cfg, absPath, err
	}

	// 2. Check executable directory
	if exePath, err := os.Executable(); err == nil {
		exeConfig := filepath.Join(filepath.Dir(exePath), ConfigFileName)
		if _, err := os.Stat(exeConfig); err == nil {
			cfg, err := LoadFromFile(exeConfig, envSaveDir)
			return cfg, exeConfig, err
		}
	}

	// 3. Fallback to environment variable (legacy Xenia-only mode)
	cfg := &Config{
		XeniaSaveDir: envSaveDir,
		ConfigDir:    fallbackDir,
	}
	if err := cfg.normalizeAndValidate(); err != nil {
		return nil, "", err
	}
	return cfg, "", nil
}

// LoadFromFile loads and validates a Config from the specified JSON file path.
func LoadFromFile(path string, envSaveDir string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config file %s: %w", path, err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config file %s: %w", path, err)
	}

	cfg.ConfigDir = filepath.Dir(path)
	if strings.TrimSpace(cfg.XeniaSaveDir) == "" && strings.TrimSpace(envSaveDir) != "" {
		cfg.XeniaSaveDir = envSaveDir
	}

	if err := cfg.normalizeAndValidate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) normalizeAndValidate() error {
	c.XeniaSaveDir = strings.TrimSpace(c.XeniaSaveDir)
	if c.XeniaSaveDir != "" {
		c.XeniaSaveDir = ExpandPath(c.XeniaSaveDir)
	}

	seenIDs := make(map[string]bool)
	for i := range c.Games {
		g := &c.Games[i]
		g.ID = strings.TrimSpace(g.ID)
		g.Name = strings.TrimSpace(g.Name)
		g.Path = strings.TrimSpace(g.Path)

		if err := validateGameID(g.ID); err != nil {
			return fmt.Errorf("games[%d]: %w", i, err)
		}
		lowerID := strings.ToLower(g.ID)
		if seenIDs[lowerID] {
			return fmt.Errorf("games[%d]: duplicate game id %q", i, g.ID)
		}
		seenIDs[lowerID] = true

		if g.Path == "" {
			return fmt.Errorf("games[%d] (%s): path is required", i, g.ID)
		}
		g.Path = ExpandPath(g.Path)
	}

	if c.XeniaSaveDir == "" && len(c.Games) == 0 {
		return errors.New("no save directories configured: set xenia_save_dir or games in config.json (or SAVE_DIR in .env)")
	}

	return nil
}

func validateGameID(id string) error {
	if id == "" {
		return errors.New("game id is required")
	}
	if strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") || strings.ContainsRune(id, 0) {
		return fmt.Errorf("invalid game id %q: must not contain path separators or '..'", id)
	}
	if strings.EqualFold(id, "meta") || strings.EqualFold(id, "meta.json") {
		return fmt.Errorf("invalid game id %q: reserved name", id)
	}
	return nil
}

var winEnvVarRe = regexp.MustCompile(`%([A-Za-z_][A-Za-z0-9_]*)%`)

// ExpandPath expands leading '~', Windows '%VAR%', and POSIX '$VAR'/'${VAR}' environment variables.
func ExpandPath(p string) string {
	if p == "" {
		return ""
	}

	// Expand leading ~ to home directory
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				p = home
			} else {
				p = filepath.Join(home, p[2:])
			}
		}
	}

	// Expand Windows-style %VAR%
	p = winEnvVarRe.ReplaceAllStringFunc(p, func(match string) string {
		name := match[1 : len(match)-1]
		if val, ok := os.LookupEnv(name); ok {
			return val
		}
		return match
	})

	// Expand POSIX-style $VAR and ${VAR} (only when set in environment)
	p = os.Expand(p, func(name string) string {
		if val, ok := os.LookupEnv(name); ok {
			return val
		}
		return "$" + name
	})

	return filepath.Clean(p)
}
