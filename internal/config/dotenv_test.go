package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnv_EmptyPath_NoLocalOrGlobal(t *testing.T) {
	// No -env flag, and no .env in cwd or ~/.devagent.env (or they don't exist)
	// Should return nil (no files to load)
	err := LoadEnv("")
	if err != nil {
		t.Fatalf("LoadEnv(\"\") = %v, want nil", err)
	}
}

func TestLoadEnv_ExplicitFileNotFound(t *testing.T) {
	err := LoadEnv("/nonexistent/path/.env")
	if err == nil {
		t.Fatal("LoadEnv(nonexistent) want error, got nil")
	}
	if err.Error() != "env file not found: /nonexistent/path/.env" {
		t.Errorf("LoadEnv error = %q", err.Error())
	}
}

func TestLoadEnv_ExplicitFileExists(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	if err := os.WriteFile(envPath, []byte("TEST_KEY=from_file\n"), 0644); err != nil {
		t.Fatal(err)
	}
	err := LoadEnv(envPath)
	if err != nil {
		t.Fatalf("LoadEnv(%q) = %v, want nil", envPath, err)
	}
	if v := os.Getenv("TEST_KEY"); v != "from_file" {
		t.Errorf("TEST_KEY = %q, want from_file", v)
	}
	os.Unsetenv("TEST_KEY")
}

func TestLoadEnv_LoadError(t *testing.T) {
	// Create a directory and pass it as "env file" - godotenv will fail to parse it as .env
	dir := t.TempDir()
	err := LoadEnv(dir)
	if err == nil {
		t.Fatal("LoadEnv(directory) should error")
	}
}

// -check-config reports which files were loaded, so LoadEnvFiles must surface
// the real paths rather than hiding them behind a boolean.
func TestLoadEnvFiles_ReturnsLoadedPaths(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "custom.env")
	if err := os.WriteFile(envPath, []byte("TEST_KEY_FILES=value\n"), 0644); err != nil {
		t.Fatal(err)
	}
	files, err := LoadEnvFiles(envPath)
	if err != nil {
		t.Fatalf("LoadEnvFiles: %v", err)
	}
	if len(files) == 0 || files[0] != envPath {
		t.Fatalf("files = %v, want first element %q", files, envPath)
	}
	if v := os.Getenv("TEST_KEY_FILES"); v != "value" {
		t.Errorf("TEST_KEY_FILES = %q, want value", v)
	}
	os.Unsetenv("TEST_KEY_FILES")
}

func TestLoadEnvFiles_NothingFoundIsNotAnError(t *testing.T) {
	empty := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(empty); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(wd) }()
	t.Setenv("HOME", empty)

	files, err := LoadEnvFiles("")
	if err != nil {
		t.Fatalf("LoadEnvFiles(\"\") error = %v", err)
	}
	if len(files) != 0 {
		t.Fatalf("files = %v, want none", files)
	}
}
