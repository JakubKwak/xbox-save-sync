package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"xbox-save-sync/internal/config"
	"xbox-save-sync/internal/s3"
	"xbox-save-sync/internal/sync"

	"github.com/joho/godotenv"
)

func main() {
	// Try loading .env from current working directory first, then fallback to executable directory
	envDir := "."
	if err := godotenv.Load(".env"); err != nil {
		if exePath, err := os.Executable(); err == nil {
			exeDir := filepath.Dir(exePath)
			exeEnv := filepath.Join(exeDir, ".env")
			if err := godotenv.Load(exeEnv); err == nil {
				envDir = exeDir
				log.Printf("Loaded .env from %s\n", exeEnv)
			} else {
				log.Println("No .env file found, using environment variables")
			}
		} else {
			log.Println("No .env file found, using environment variables")
		}
	}

	prefix := os.Getenv("CLOUD_PREFIX")
	bucket := os.Getenv("AWS_S3_BUCKET")
	region := os.Getenv("AWS_REGION")

	if bucket == "" {
		fmt.Fprintln(os.Stderr, "Error: AWS_S3_BUCKET environment variable is not set")
		os.Exit(1)
	}

	cfg, configPath, err := config.Load(envDir, os.Getenv("SAVE_DIR"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading config: %s\n", err.Error())
		os.Exit(1)
	}
	if configPath != "" {
		log.Printf("Loaded config from %s\n", configPath)
	}

	store, err := s3.New(bucket, prefix, region)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading S3 Client: %s\n", err.Error())
		os.Exit(1)
	}

	targets := make([]sync.GameTarget, len(cfg.Games))
	for i, g := range cfg.Games {
		targets[i] = sync.GameTarget{
			ID:        g.ID,
			Name:      g.Name,
			LocalPath: g.Path,
		}
	}

	syncer := sync.NewWithOptions(store, sync.Options{
		XeniaSaveDir: cfg.XeniaSaveDir,
		MetaPath:     cfg.MetaPath(),
		Games:        targets,
	})
	if err = syncer.Sync(); err != nil {
		fmt.Fprintf(os.Stderr, "Error Syncing: %s\n", err.Error())
		os.Exit(1)
	}
}
