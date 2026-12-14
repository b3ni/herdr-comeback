package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain lets a test run comeback as herdr does: the test binary, launched again with COMEBACK_RUN_MAIN=1, is
// comeback with the arguments it is given.
func TestMain(m *testing.M) {
	if os.Getenv("COMEBACK_RUN_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runComeback runs comeback on sampleSession with a fake herdr (both live panes, each an empty bash) and the given
// config folder. It returns what comeback writes and the herdr calls it made, one per line.
func runComeback(t *testing.T, configDir string, args ...string) (string, string) {
	t.Helper()
	return runComebackWith(t, sampleSession, configDir, "", args...)
}

// runComebackWith is runComeback with the session.json it is given and, if it is not empty, herdr's state folder for
// the plugin (HERDR_PLUGIN_STATE_DIR).
func runComebackWith(t *testing.T, session, configDir, stateDir string, args ...string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	sessionDir := filepath.Join(dir, "session")
	if err := os.Mkdir(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "session.json"), []byte(session), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := filepath.Join(dir, "calls.log")
	herdr := filepath.Join(dir, "herdr")
	script := `#!/bin/sh
echo "$*" >> '` + calls + `'
case "$2" in
list) echo '{"result":{"panes":[{"pane_id":"wG:pS","label":"omnitool"},{"pane_id":"wF:p2Y","label":"viewer"}]}}' ;;
process-info) echo '{"result":{"process_info":{"shell_pid":10,"foreground_processes":[{"pid":10,"argv":["/bin/bash"]}]}}}' ;;
esac
`
	if err := os.WriteFile(herdr, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], append(args, "--session", sessionDir)...)
	// Never the real herdr: none of the session's HERDR_* variables reach comeback.
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "HERDR_") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, "COMEBACK_RUN_MAIN=1", "HERDR_BIN_PATH="+herdr, "HERDR_PLUGIN_CONFIG_DIR="+configDir)
	if stateDir != "" {
		cmd.Env = append(cmd.Env, "HERDR_PLUGIN_STATE_DIR="+stateDir)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("comeback %v: %v\n%s", args, err, out)
	}
	data, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), string(data)
}

func TestFirstRunRelaunchesNothingAndSaysHowToAllow(t *testing.T) {
	configDir := t.TempDir()
	out, calls := runComeback(t, configDir)
	path := filepath.Join(configDir, "allowed.txt")
	for _, want := range []string{
		`wF:p2Y (omni): skipped, not allowed; to allow it, add "omni" to ` + path + "\n",
		`wG:pS (omni): skipped, not allowed; to allow it, add "omni" to ` + path + "\n",
		"comeback: 0 launched, 2 skipped, 0 failed\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the output does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(calls, "pane run") {
		t.Errorf("it ran something in a pane:\n%s", calls)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("it did not create allowed.txt: %v", err)
	}
}

func TestDryRunOptionLaunchesNothing(t *testing.T) {
	configDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(configDir, "allowed.txt"), []byte("omni\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, calls := runComeback(t, configDir, "--dry-run")
	for _, want := range []string{
		"wF:p2Y: would run `exec /usr/bin/omni panel`\n",
		"wG:pS: would run `exec omni panel --cada 30s`\n",
		"comeback: 2 would launch, 0 skipped, 0 failed\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the output does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(calls, "pane run") {
		t.Errorf("it ran something in a pane:\n%s", calls)
	}
}

func TestRelaunchTalksToHerdrWithTheRightArguments(t *testing.T) {
	configDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(configDir, "allowed.txt"), []byte("omni\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, calls := runComeback(t, configDir)
	lines := strings.Split(strings.TrimSpace(calls), "\n")
	have := map[string]bool{}
	for _, l := range lines {
		have[l] = true
	}
	for _, want := range []string{
		"pane list",
		"pane process-info --pane wG:pS",
		"pane process-info --pane wF:p2Y",
		"pane run wG:pS exec omni panel --cada 30s",
		"pane run wF:p2Y exec /usr/bin/omni panel",
	} {
		if !have[want] {
			t.Errorf("herdr was not called with %q; calls:\n%s", want, calls)
		}
	}
	if want := "comeback: 2 launched, 0 skipped, 0 failed\n"; !strings.Contains(out, want) {
		t.Errorf("the output does not say %q:\n%s", want, out)
	}
}

// fakeEnv prepares what run reads from the environment: a session folder with sampleSession, a config folder that
// allows omni, and a herdr that lists both panes as an empty bash and fails `pane run` if runFails.
func fakeEnv(t *testing.T, runFails bool) (sessionDir string) {
	t.Helper()
	dir := t.TempDir()
	sessionDir = filepath.Join(dir, "session")
	if err := os.Mkdir(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "session.json"), []byte(sampleSession), 0o644); err != nil {
		t.Fatal(err)
	}
	configDir := filepath.Join(dir, "config")
	if err := os.Mkdir(configDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "allowed.txt"), []byte("omni\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
case "$2" in
list) echo '{"result":{"panes":[{"pane_id":"wG:pS","label":"omnitool"},{"pane_id":"wF:p2Y","label":"viewer"}]}}' ;;
process-info) echo '{"result":{"process_info":{"shell_pid":10,"foreground_processes":[{"pid":10,"argv":["/bin/bash"]}]}}}' ;;
run) ` + map[bool]string{true: "echo boom >&2; exit 1", false: "exit 0"}[runFails] + ` ;;
esac
`
	herdr := filepath.Join(dir, "herdr")
	if err := os.WriteFile(herdr, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_BIN_PATH", herdr)
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", configDir)
	t.Setenv("HERDR_SOCKET_PATH", "")
	return sessionDir
}

func TestRunFailsWhenAPaneCannotBeRelaunched(t *testing.T) {
	sessionDir := fakeEnv(t, true)
	err := run(sessionDir, false)
	if err == nil || !strings.Contains(err.Error(), "2 panes could not be relaunched") {
		t.Errorf("err = %v, want it to say that 2 panes could not be relaunched", err)
	}
	if err := run(sessionDir, true); err != nil {
		t.Errorf("with --dry-run nothing is run, so nothing fails: err = %v", err)
	}
}

func TestRunWithoutAFailureSucceeds(t *testing.T) {
	if err := run(fakeEnv(t, false), false); err != nil {
		t.Errorf("err = %v", err)
	}
}

func TestRunFindsTheSessionNextToTheSocket(t *testing.T) {
	sessionDir := fakeEnv(t, false)
	t.Setenv("HERDR_SOCKET_PATH", filepath.Join(sessionDir, "herdr.sock"))
	if err := run("", false); err != nil {
		t.Errorf("err = %v, want it to read session.json from the folder of HERDR_SOCKET_PATH", err)
	}
}

func TestRunNeedsASessionOrASocket(t *testing.T) {
	fakeEnv(t, false)
	err := run("", false)
	if err == nil || !strings.Contains(err.Error(), "HERDR_SOCKET_PATH") {
		t.Errorf("err = %v, want one that names HERDR_SOCKET_PATH", err)
	}
}

func TestReadAllowedFailsIfItCannotReadTheFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "allowed.txt"), 0o755); err != nil { // not a file: reading it fails
		t.Fatal(err)
	}
	if allowed, err := readAllowed(dir); err == nil {
		t.Errorf("allowed = %v, want an error", allowed)
	}
}
