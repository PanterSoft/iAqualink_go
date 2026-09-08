package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(path, []byte(`
# a comment
IAQUALINK_EMAIL=you@example.com
IAQUALINK_PASSWORD = "p@ss=word#1"
QUOTED='single'
ALREADY_SET=from-file
`), 0o600)

	t.Setenv("ALREADY_SET", "from-env")
	t.Setenv("IAQUALINK_EMAIL", "")
	os.Unsetenv("IAQUALINK_EMAIL")

	if err := loadDotEnv(path); err != nil {
		t.Fatalf("loadDotEnv: %v", err)
	}
	for k, want := range map[string]string{
		"IAQUALINK_EMAIL":    "you@example.com",
		"IAQUALINK_PASSWORD": "p@ss=word#1", // '=' and '#' are literal after the first '='
		"QUOTED":             "single",
		"ALREADY_SET":        "from-env", // a real env var wins over the file
	} {
		if got := os.Getenv(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

func TestLoadDotEnvMissingFileIsFine(t *testing.T) {
	if err := loadDotEnv(filepath.Join(t.TempDir(), "nope")); err != nil {
		t.Errorf("missing .env should be ignored, got %v", err)
	}
}

func TestLoadDotEnvRejectsGarbage(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(path, []byte("this is not an assignment\n"), 0o600)
	if err := loadDotEnv(path); err == nil {
		t.Error("want an error for a line with no '='")
	}
}
