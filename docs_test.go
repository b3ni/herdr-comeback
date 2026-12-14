package main

import (
	"os"
	"strings"
	"testing"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestLicenseIsMIT(t *testing.T) {
	text := readFile(t, "LICENSE")
	for _, want := range []string{"MIT License", "Permission is hereby granted, free of charge"} {
		if !strings.Contains(text, want) {
			t.Errorf("LICENSE does not say %q", want)
		}
	}
}

func TestReadmeExplainsWhatItDoesAndHowToInstall(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, want := range []string{
		"launch_argv", "session.json", "empty shell", // the problem
		"[[startup]]", "--dry-run", // when it runs
		"herdr plugin install b3ni/herdr-comeback", "herdr plugin update", // install and update
		"allowed.txt", "herdr plugin config-dir herdr-comeback", // configure
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md does not mention %q", want)
		}
	}
	// Every id in the manifest (the plugin's and its actions') is in the README, so it does not fall behind.
	for _, line := range strings.Split(readFile(t, "herdr-plugin.toml"), "\n") {
		id, ok := strings.CutPrefix(strings.TrimSpace(line), "id = ")
		if ok && !strings.Contains(readme, strings.Trim(id, `"`)) {
			t.Errorf("README.md does not mention the id %s of herdr-plugin.toml", id)
		}
	}
}

func TestReadmeHasSecurityAndLimitations(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, want := range []string{
		"## Security", "the only thing running is the shell", // what it touches
		"## Limitations", "version 3", "0.9.5", "Linux and macOS", "layout", // what it cannot do
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md does not mention %q", want)
		}
	}
	// Nothing left of the old README in Spanish, nor of its author's setup.
	for _, old := range []string{"permitidos", "relanzar", "simulacro", "omni", "~/b3"} {
		if strings.Contains(strings.ToLower(readme), old) {
			t.Errorf("README.md still says %q", old)
		}
	}
}

func TestReadmeExplainsThatItRemembersTheCommands(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, want := range []string{"state.json", "state folder", "every restart"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md does not mention %q", want)
		}
	}
	if strings.Contains(readme, "keeps no state of its own") {
		t.Error("README.md still says that the plugin keeps no state")
	}
}
