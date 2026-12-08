package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/joho/godotenv"
)

// LoadEnv loads environment variables from .env files.
// It is a thin wrapper over LoadEnvFiles for callers that do not need the
// list of files that were actually loaded.
func LoadEnv(envFile string) error {
	_, err := LoadEnvFiles(envFile)
	return err
}

// LoadEnvFiles loads environment variables from .env files and returns the
// paths that were actually loaded, in the order they were applied.
// Priority (highest to lowest):
//  1. Already set environment variables (never overwritten)
//  2. Explicitly specified env file via -env flag
//  3. .env file in the current working directory
//  4. .env file in the user's home directory (~/.devagent.env)
//
// A nil slice and nil error mean "no .env file was found" — not a failure.
func LoadEnvFiles(envFile string) ([]string, error) {
	var files []string

	if envFile != "" {
		if _, err := os.Stat(envFile); err != nil {
			return nil, fmt.Errorf("env file not found: %s", envFile)
		}
		files = append(files, envFile)
	}

	if cwd, err := os.Getwd(); err == nil {
		local := filepath.Join(cwd, ".env")
		if _, err := os.Stat(local); err == nil {
			files = append(files, local)
		}
	}

	if home, err := os.UserHomeDir(); err == nil {
		global := filepath.Join(home, ".devagent.env")
		if _, err := os.Stat(global); err == nil {
			files = append(files, global)
		}
	}

	if len(files) == 0 {
		return nil, nil
	}

	// godotenv.Load does NOT overwrite existing env vars
	if err := godotenv.Load(files...); err != nil {
		return files, fmt.Errorf("load env: %w", err)
	}

	return files, nil
}
