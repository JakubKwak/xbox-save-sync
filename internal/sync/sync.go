package sync

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"xbox-save-sync/internal/mapping"

	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

const metaFileName string = "meta.json"

const baseGameId string = "FFFE07D1"

type store interface {
	Download(filename string) ([]byte, error)
	Upload(filename string, data []byte) error
}

// GameTarget defines a single game's cloud ID, display name, and local save directory.
type GameTarget struct {
	ID        string
	Name      string
	LocalPath string
}

// Options configures a Syncer with Xenia auto-discovery and/or explicitly configured games.
type Options struct {
	XeniaSaveDir string
	MetaPath     string
	Games        []GameTarget
}

type Syncer struct {
	store        store
	xeniaSaveDir string
	metaPath     string
	customGames  []GameTarget
}

type metadata struct {
	Games map[string]time.Time `json:"games"`
}

// New creates a Syncer configured for Xenia-only syncing with local metadata inside savePath.
func New(store store, savePath string) *Syncer {
	return NewWithOptions(store, Options{
		XeniaSaveDir: savePath,
		MetaPath:     filepath.Join(savePath, metaFileName),
	})
}

// NewWithOptions creates a Syncer supporting both Xenia auto-discovery and custom game directories.
func NewWithOptions(store store, opts Options) *Syncer {
	metaPath := opts.MetaPath
	if metaPath == "" {
		if opts.XeniaSaveDir != "" {
			metaPath = filepath.Join(opts.XeniaSaveDir, metaFileName)
		} else {
			metaPath = metaFileName
		}
	}
	return &Syncer{
		store:        store,
		xeniaSaveDir: opts.XeniaSaveDir,
		metaPath:     metaPath,
		customGames:  opts.Games,
	}
}

func isGameDir(name string) bool {
	if strings.EqualFold(name, baseGameId) {
		return false
	}
	if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".bak") || strings.Contains(name, "-tmp-") {
		return false
	}
	// Xenia title IDs are 8-character hexadecimal strings
	if len(name) != 8 {
		return false
	}
	for _, c := range name {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func (s *Syncer) cleanStaleXeniaArtifacts() {
	if s.xeniaSaveDir == "" {
		return
	}
	entries, err := os.ReadDir(s.xeniaSaveDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.Contains(name, "-tmp-") || strings.HasSuffix(name, ".bak") {
			_ = os.RemoveAll(filepath.Join(s.xeniaSaveDir, name))
		}
	}
}

func (s *Syncer) Sync() error {
	if s.xeniaSaveDir != "" {
		if err := os.MkdirAll(s.xeniaSaveDir, 0755); err != nil {
			return fmt.Errorf("ensuring Xenia save directory: %w", err)
		}
		s.cleanStaleXeniaArtifacts()
	}

	metaLocal, err := s.readMetaLocal()
	if err != nil {
		return err
	}

	metaCloud, err := s.readMetaCloud()
	if err != nil {
		return err
	}

	targets, err := s.resolveTargets(metaCloud)
	if err != nil {
		return err
	}

	// Log any cloud games that are not configured on this device
	var skipped []string
	for id := range metaCloud.Games {
		if _, ok := targets[id]; !ok {
			skipped = append(skipped, id)
		}
	}
	sort.Strings(skipped)
	for _, id := range skipped {
		fmt.Printf("Skipping %s (not configured on this device).\n", id)
	}

	// Sort target IDs for deterministic sync order
	targetIDs := make([]string, 0, len(targets))
	for id := range targets {
		targetIDs = append(targetIDs, id)
	}
	sort.Strings(targetIDs)

	var errs []string
	for _, id := range targetIDs {
		target := targets[id]

		var cloudVer *time.Time
		if ver, ok := metaCloud.Games[id]; ok && !ver.IsZero() {
			v := ver
			cloudVer = &v
		}

		var localVer *time.Time
		if ver, ok := metaLocal.Games[id]; ok && !ver.IsZero() {
			v := ver
			localVer = &v
		}

		newVer, err := s.syncTarget(target, cloudVer, localVer)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %s", target.ID, err.Error()))
			fmt.Printf("Error syncing %s: %s\n", target.displayName(), err)
			continue
		}

		if newVer != nil {
			metaCloud.Games[id] = *newVer
			metaLocal.Games[id] = *newVer

			if err := s.writeMetaCloud(metaCloud); err != nil {
				return fmt.Errorf("saving cloud metadata: %w", err)
			}
			if err := s.writeMetaLocal(metaLocal); err != nil {
				return fmt.Errorf("saving local metadata: %w", err)
			}
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("failed syncing games: %s", strings.Join(errs, "; "))
	}
	return nil
}

func (s *Syncer) resolveTargets(metaCloud metadata) (map[string]GameTarget, error) {
	targets := make(map[string]GameTarget)

	// 1. Explicitly configured custom/recompiled games take precedence
	for _, g := range s.customGames {
		name := g.Name
		if name == "" {
			if isGameDir(g.ID) {
				name = mapping.Title(g.ID)
			} else {
				name = g.ID
			}
		}
		targets[g.ID] = GameTarget{
			ID:        g.ID,
			Name:      name,
			LocalPath: filepath.Clean(g.LocalPath),
		}
	}

	if s.xeniaSaveDir == "" {
		return targets, nil
	}

	// 2. Auto-discover local Xenia game directories
	entries, err := os.ReadDir(s.xeniaSaveDir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		game := entry.Name()
		if !isGameDir(game) {
			continue
		}
		if _, exists := targets[game]; !exists {
			targets[game] = GameTarget{
				ID:        game,
				Name:      mapping.Title(game),
				LocalPath: filepath.Join(s.xeniaSaveDir, game),
			}
		}
	}

	// 3. Auto-discover cloud Xenia games (8-char hex title IDs)
	for game := range metaCloud.Games {
		if !isGameDir(game) {
			continue
		}
		if _, exists := targets[game]; !exists {
			targets[game] = GameTarget{
				ID:        game,
				Name:      mapping.Title(game),
				LocalPath: filepath.Join(s.xeniaSaveDir, game),
			}
		}
	}

	return targets, nil
}

func (t GameTarget) displayName() string {
	if t.Name != "" {
		return t.Name
	}
	return t.ID
}

func (s *Syncer) syncTarget(target GameTarget, cloudVer *time.Time, localVer *time.Time) (*time.Time, error) {
	title := target.displayName()
	fmt.Println("Syncing game " + title)

	latestLocalWrite, err := getLatestModTime(target.LocalPath)
	hasLocalFiles := err == nil && !latestLocalWrite.IsZero()
	hasCloud := cloudVer != nil && !cloudVer.IsZero()
	hasLocalVer := localVer != nil && !localVer.IsZero()

	// Case 1: Game exists in cloud, but no local files or no prior local sync
	if hasCloud && (!hasLocalFiles || !hasLocalVer) {
		if hasLocalFiles {
			// Both exist, but this device hasn't synced with cloud before. Prompt conflict resolution.
			return s.promptResolveConflict(target, latestLocalWrite, *cloudVer)
		}
		if err := s.downloadGame(target, cloudVer); err != nil {
			return nil, err
		}
		return cloudVer, nil
	}

	// Case 2: Game exists only locally (new game, no cloud save yet)
	if !hasCloud && hasLocalFiles {
		if err := s.uploadGame(target); err != nil {
			return nil, err
		}
		ver := time.Now().UTC()
		return &ver, nil
	}

	// Case 3: Neither cloud nor local has save files
	if !hasCloud && !hasLocalFiles {
		fmt.Println("No save files found for " + title + ". Skipping.")
		return nil, nil
	}

	// Case 4: Both exist and were previously synced
	localModified := latestLocalWrite.After(*localVer)
	cloudChanged := !cloudVer.Equal(*localVer)

	if !localModified && !cloudChanged {
		fmt.Println("No change detected for " + title + ". Skipping.")
		return nil, nil
	}

	if localModified && !cloudChanged {
		if err := s.uploadGame(target); err != nil {
			return nil, err
		}
		ver := time.Now().UTC()
		return &ver, nil
	}

	if !localModified && cloudChanged {
		if err := s.downloadGame(target, cloudVer); err != nil {
			return nil, err
		}
		return cloudVer, nil
	}

	// True conflict: both modified since last sync
	return s.promptResolveConflict(target, latestLocalWrite, *cloudVer)
}

func (s *Syncer) promptResolveConflict(target GameTarget, localTime, cloudTime time.Time) (*time.Time, error) {
	reader := bufio.NewReader(os.Stdin)
	fmt.Printf("\nConflict detected for %s:\n", target.displayName())
	fmt.Printf("  Local save modified: %s\n", localTime.Local().Format(time.RFC1123))
	fmt.Printf("  Cloud save uploaded: %s\n", cloudTime.Local().Format(time.RFC1123))
	fmt.Println("  Download (Y/D) - Upload (X/U) - Cancel (B/C)")

	for {
		fmt.Print("Choice (Y/X/B): ")
		text, err := reader.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("reading input: %w", err)
		}
		text = strings.TrimSpace(strings.ToUpper(text))
		if len(text) == 0 {
			continue
		}
		character := text[0]
		switch character {
		case 'Y', 'D':
			if err := s.downloadGame(target, &cloudTime); err != nil {
				return nil, err
			}
			return &cloudTime, nil
		case 'X', 'U':
			if err := s.uploadGame(target); err != nil {
				return nil, err
			}
			ver := time.Now().UTC()
			return &ver, nil
		case 'B', 'C', 'Q':
			fmt.Println("Skipped.")
			return nil, nil
		default:
			fmt.Printf("Unknown input: %s\n", text)
		}
	}
}

func (s *Syncer) uploadGame(target GameTarget) error {
	fmt.Println("Uploading...")

	data, err := zipDir(target.LocalPath)
	if err != nil {
		return fmt.Errorf("cannot zip save: %w", err)
	}

	if err := s.store.Upload(target.ID+".zip", data); err != nil {
		return fmt.Errorf("cannot upload save: %w", err)
	}

	fmt.Println("Done.")
	return nil
}

func (s *Syncer) downloadGame(target GameTarget, cloudVer *time.Time) error {
	fmt.Println("Downloading...")

	zipData, err := s.store.Download(target.ID + ".zip")
	if err != nil {
		return fmt.Errorf("cannot download save: %w", err)
	}

	targetDir := filepath.Clean(target.LocalPath)
	parentDir := filepath.Dir(targetDir)
	baseName := filepath.Base(targetDir)

	// Ensure parent directory exists (handles freshly installed recompiles)
	if err := os.MkdirAll(parentDir, 0755); err != nil {
		return fmt.Errorf("cannot create parent directory: %w", err)
	}

	// Clean up any stale temp directories matching this game
	tmpPrefix := baseName + "-tmp-"
	if entries, err := os.ReadDir(parentDir); err == nil {
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), tmpPrefix) {
				_ = os.RemoveAll(filepath.Join(parentDir, entry.Name()))
			}
		}
	}

	// Extract to a temporary folder on the same filesystem to avoid corrupting local saves if sync breaks midway
	tmpDir, err := os.MkdirTemp(parentDir, tmpPrefix)
	if err != nil {
		return fmt.Errorf("cannot make temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	if err := unzip(zipData, tmpDir); err != nil {
		return fmt.Errorf("cannot unzip save: %w", err)
	}

	backupDir := targetDir + ".bak"
	_ = os.RemoveAll(backupDir)

	// Move existing save to backup dir if it exists
	if _, err := os.Stat(targetDir); err == nil {
		if err := os.Rename(targetDir, backupDir); err != nil {
			return fmt.Errorf("cannot backup save: %w", err)
		}
	}

	// Move new save into place
	if err := os.Rename(tmpDir, targetDir); err != nil {
		_ = os.Rename(backupDir, targetDir)
		return fmt.Errorf("cannot move new save: %w", err)
	}

	// Clamp extracted files' mtime to cloudVer to prevent false upload triggers
	if cloudVer != nil && !cloudVer.IsZero() {
		_ = clampModTime(targetDir, *cloudVer)
	}

	_ = os.RemoveAll(backupDir)

	fmt.Println("Done.")
	return nil
}

func clampModTime(dirPath string, maxTime time.Time) error {
	return filepath.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() && info.ModTime().After(maxTime) {
			_ = os.Chtimes(path, maxTime, maxTime)
		}
		return nil
	})
}

func readMetaFile(path string) (metadata, error) {
	meta := metadata{Games: make(map[string]time.Time)}
	data, err := os.ReadFile(path)
	if err != nil {
		return meta, err
	}

	if len(data) == 0 {
		return meta, nil
	}

	if err := json.Unmarshal(data, &meta); err != nil {
		return meta, err
	}
	if meta.Games == nil {
		meta.Games = make(map[string]time.Time)
	}

	return meta, nil
}

func (s *Syncer) readMetaLocal() (metadata, error) {
	meta, err := readMetaFile(s.metaPath)
	if err == nil {
		return meta, nil
	}
	if !os.IsNotExist(err) {
		return meta, err
	}

	// If local meta.json isn't found alongside config.json, attempt to migrate from the legacy Xenia directory
	if s.xeniaSaveDir != "" {
		legacyPath := filepath.Join(s.xeniaSaveDir, metaFileName)
		if filepath.Clean(legacyPath) != filepath.Clean(s.metaPath) {
			legacyMeta, legacyErr := readMetaFile(legacyPath)
			if legacyErr == nil {
				fmt.Printf("Migrating local metadata from %s to %s\n", legacyPath, s.metaPath)
				if writeErr := s.writeMetaLocal(legacyMeta); writeErr != nil {
					return legacyMeta, fmt.Errorf("writing migrated metadata to %s: %w", s.metaPath, writeErr)
				}
				return legacyMeta, nil
			}
			if !os.IsNotExist(legacyErr) {
				return meta, legacyErr
			}
		}
	}

	fmt.Println("Could not find local metadata file, creating new one")
	return metadata{Games: make(map[string]time.Time)}, nil
}

func (s *Syncer) readMetaCloud() (metadata, error) {
	meta := metadata{Games: make(map[string]time.Time)}
	data, err := s.store.Download(metaFileName)
	if err != nil {
		var noSuchKey *s3types.NoSuchKey
		var apiErr smithy.APIError
		if errors.As(err, &noSuchKey) || (errors.As(err, &apiErr) && (apiErr.ErrorCode() == "NoSuchKey" || apiErr.ErrorCode() == "NotFound")) {
			fmt.Println("Metadata does not exist yet:", metaFileName)
			return meta, nil
		}

		return meta, err
	}

	if len(data) == 0 {
		return meta, nil
	}

	if err := json.Unmarshal(data, &meta); err != nil {
		return meta, err
	}
	if meta.Games == nil {
		meta.Games = make(map[string]time.Time)
	}

	return meta, nil
}

func (s *Syncer) writeMetaCloud(meta metadata) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}

	return s.store.Upload(metaFileName, data)
}

func (s *Syncer) writeMetaLocal(meta metadata) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(s.metaPath), 0755); err != nil {
		return err
	}

	tmpPath := s.metaPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmpPath, s.metaPath)
}

func getLatestModTime(dirPath string) (time.Time, error) {
	var latest time.Time

	err := filepath.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			if info.ModTime().After(latest) {
				latest = info.ModTime()
			}
		}
		return nil
	})

	return latest, err
}
