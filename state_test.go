package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/quick"
)

func TestMergeKeepsWhatSessionDoesNotHaveAndSessionWins(t *testing.T) {
	remembered := []Saved{
		{PaneID: "wG:pD", Label: "old", Argv: []string{"btop"}},
		{PaneID: "wG:pS", Label: "omnitool", Argv: []string{"omni", "panel"}},
	}
	fromSession := []Saved{
		{PaneID: "wF:p2Y", Label: "viewer", Argv: []string{"lazygit"}},
		{PaneID: "wG:pS", Label: "omnitool", Argv: []string{"omni", "panel", "--cada", "30s"}},
	}
	want := []Saved{
		{PaneID: "wF:p2Y", Label: "viewer", Argv: []string{"lazygit"}},
		{PaneID: "wG:pD", Label: "old", Argv: []string{"btop"}},
		{PaneID: "wG:pS", Label: "omnitool", Argv: []string{"omni", "panel", "--cada", "30s"}},
	}
	if got := mergeSaved(remembered, fromSession); !reflect.DeepEqual(got, want) {
		t.Errorf("mergeSaved = %+v, want %+v", got, want)
	}
}

func TestKeepLiveForgetsThePanesThatNoLongerExist(t *testing.T) {
	saved := []Saved{
		{PaneID: "a:p1", Label: "x", Argv: []string{"omni"}},
		{PaneID: "a:p2", Label: "y", Argv: []string{"omni"}},
	}
	got := keepLive(saved, []Pane{{"a:p2", "other label"}, {"a:p3", "z"}})
	if want := saved[1:]; !reflect.DeepEqual(got, want) {
		t.Errorf("keepLive = %+v, want %+v (a live pane stays even if its label changed)", got, want)
	}
}

func TestMemoryIsWrittenAndReadBack(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state") // it does not exist yet
	panes := []Saved{{PaneID: "wG:pS", Label: "omnitool", Cwd: "/p", Argv: []string{"omni", "panel", "--cada", "30s"}}}
	if err := writeMemory(dir, panes); err != nil {
		t.Fatal(err)
	}
	got, err := readMemory(dir)
	if err != nil || !reflect.DeepEqual(got, panes) {
		t.Errorf("readMemory = %+v, err = %v, want %+v", got, err, panes)
	}
	text := readFile(t, filepath.Join(dir, "state.json"))
	for _, want := range []string{`"pane_id"`, `"wG:pS"`, `"label"`, `"omnitool"`, `"argv"`, `"30s"`} {
		if !strings.Contains(text, want) {
			t.Errorf("state.json does not say %s:\n%s", want, text)
		}
	}
}

func TestWithoutAStateFolderThereIsNoMemory(t *testing.T) {
	if got, err := readMemory(""); err != nil || got != nil {
		t.Errorf("readMemory(\"\") = %+v, %v", got, err)
	}
	if err := writeMemory("", []Saved{{PaneID: "a:p1", Argv: []string{"omni"}}}); err != nil {
		t.Errorf("writeMemory(\"\") = %v, want nothing to do", err)
	}
	if got, err := readMemory(t.TempDir()); err != nil || got != nil {
		t.Errorf("a folder without state.json: %+v, %v", got, err)
	}
}

func TestReadMemoryDropsEntriesWithoutACommandOrAnId(t *testing.T) {
	dir := t.TempDir()
	data := `{"panes":[{"pane_id":"a:p1","label":"x","argv":[]},{"pane_id":"","argv":["omni"]},{"pane_id":"a:p2","label":"y","argv":["omni"]}]}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readMemory(dir)
	if want := []Saved{{PaneID: "a:p2", Label: "y", Argv: []string{"omni"}}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("readMemory = %+v, err = %v, want %+v", got, err, want)
	}
}

func TestReadMemoryFailsWithBrokenJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte("{no"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readMemory(dir); err == nil {
		t.Error("want an error with broken JSON")
	}
}

// A session where herdr has lost the command of both panes: the second restart of the bug.
const sessionWithoutCommands = `{"version":3,"workspaces":[
 {"id":"wG","public_pane_numbers":{"31":25},"tabs":[{"panes":{"31":{"cwd":"/p","label":"omnitool"}}}]},
 {"id":"wF","public_pane_numbers":{"20":94},"tabs":[{"panes":{"20":{"cwd":"/q","label":"viewer"}}}]}]}`

func allowOmni(t *testing.T) string {
	t.Helper()
	configDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(configDir, "allowed.txt"), []byte("omni\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return configDir
}

func TestRunRemembersThePanesAndForgetsTheDeadOnes(t *testing.T) {
	stateDir := t.TempDir()
	stale := []Saved{{PaneID: "wX:p1", Label: "gone", Argv: []string{"omni"}}} // no live pane has this id
	if err := writeMemory(stateDir, stale); err != nil {
		t.Fatal(err)
	}
	out, _ := runComebackWith(t, sampleSession, allowOmni(t), stateDir)
	got, err := readMemory(stateDir)
	want := []Saved{
		{PaneID: "wF:p2Y", Label: "viewer", Cwd: "/q", Argv: []string{"/usr/bin/omni", "panel"}},
		{PaneID: "wG:pS", Label: "omnitool", Cwd: "/p", Argv: []string{"omni", "panel", "--cada", "30s"}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("state.json has %+v (err = %v), want %+v\n%s", got, err, want, out)
	}
}

func TestSecondRestartRelaunchesFromTheMemory(t *testing.T) {
	stateDir, configDir := t.TempDir(), allowOmni(t)
	// First restart: session.json has the commands, and the plugin relaunches and remembers them.
	_, calls := runComebackWith(t, sampleSession, configDir, stateDir)
	if !strings.Contains(calls, "pane run wG:pS exec omni panel --cada 30s") {
		t.Fatalf("the first restart did not relaunch:\n%s", calls)
	}
	// Second restart: herdr saved the session without them (as the relaunched panes were not opened with a command).
	out, calls := runComebackWith(t, sessionWithoutCommands, configDir, stateDir)
	for _, want := range []string{"pane run wG:pS exec omni panel --cada 30s", "pane run wF:p2Y exec /usr/bin/omni panel"} {
		if !strings.Contains(calls, want) {
			t.Errorf("the second restart did not call %q:\n%s\n%s", want, calls, out)
		}
	}
	if !strings.Contains(out, "comeback: 2 launched, 0 skipped, 0 failed\n") {
		t.Errorf("unexpected output:\n%s", out)
	}
	// ... and it still remembers them for the third.
	if got, err := readMemory(stateDir); err != nil || len(got) != 2 {
		t.Errorf("after the second restart it remembers %+v (err = %v), want 2 panes", got, err)
	}
}

func TestMemoryDoesNotRelaunchAPaneWhoseLabelChanged(t *testing.T) {
	stateDir := t.TempDir()
	if err := writeMemory(stateDir, []Saved{{PaneID: "wG:pS", Label: "was something else", Argv: []string{"omni", "panel"}}}); err != nil {
		t.Fatal(err)
	}
	out, calls := runComebackWith(t, sessionWithoutCommands, allowOmni(t), stateDir)
	if strings.Contains(calls, "pane run") || !strings.Contains(out, `its label is now "omnitool", not "was something else"`) {
		t.Errorf("it should have skipped the pane:\n%s\n%s", calls, out)
	}
}

func TestDryRunDoesNotWriteTheMemory(t *testing.T) {
	stateDir := t.TempDir()
	runComebackWith(t, sampleSession, allowOmni(t), stateDir, "--dry-run")
	if _, err := os.Stat(filepath.Join(stateDir, "state.json")); !os.IsNotExist(err) {
		t.Errorf("--dry-run wrote state.json (err = %v)", err)
	}
}

func TestABrokenMemoryDoesNotStopTheRelaunch(t *testing.T) {
	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateDir, "state.json"), []byte("{no"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, calls := runComebackWith(t, sampleSession, allowOmni(t), stateDir)
	if !strings.Contains(calls, "pane run wG:pS") || !strings.Contains(out, "state.json") {
		t.Errorf("it should relaunch and warn about state.json:\n%s\n%s", calls, out)
	}
	if got, err := readMemory(stateDir); err != nil || len(got) != 2 {
		t.Errorf("it should rewrite state.json: %+v, %v", got, err)
	}
}

func TestItListsThePanesOnlyOnce(t *testing.T) {
	for name, stateDir := range map[string]string{"without a state folder": "", "with a state folder": t.TempDir()} {
		_, calls := runComebackWith(t, sampleSession, allowOmni(t), stateDir)
		if n := strings.Count(calls, "pane list\n"); n != 1 {
			t.Errorf("%s: pane list was called %d times, want 1:\n%s", name, n, calls)
		}
	}
}

func TestWritingTheMemoryAtTheSameTimeLeavesAValidFileAndNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	panes := []Saved{{PaneID: "wG:pS", Label: "omnitool", Argv: []string{"omni", "panel"}}}
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		go func() { errs <- writeMemory(dir, panes) }()
	}
	for i := 0; i < 20; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("writeMemory: %v", err)
		}
	}
	got, err := readMemory(dir)
	if err != nil || !reflect.DeepEqual(got, panes) {
		t.Fatalf("readMemory = %v, %v; want %v", got, err, panes)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != stateFile {
		t.Fatalf("the folder should only have %s, has %v", stateFile, entries)
	}
}

func TestMemoryFileIsOnlyReadableByItsOwner(t *testing.T) {
	dir := t.TempDir()
	if err := writeMemory(dir, []Saved{{PaneID: "wG:pS", Argv: []string{"tool", "--token", "abc"}}}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, stateFile))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("%s has mode %o, want 600", stateFile, perm)
	}
}

func TestWhenSessionAndMemoryDisagreeTheRunUsesSessionAndRemembersIt(t *testing.T) {
	stateDir := t.TempDir()
	old := []Saved{{PaneID: "wG:pS", Label: "omnitool", Argv: []string{"omni", "old-command"}}}
	if err := writeMemory(stateDir, old); err != nil {
		t.Fatal(err)
	}
	out, calls := runComebackWith(t, sampleSession, allowOmni(t), stateDir)
	if !strings.Contains(calls, "pane run wG:pS exec omni panel --cada 30s") || strings.Contains(calls, "old-command") {
		t.Errorf("it should relaunch with the command of session.json, not the remembered one:\n%s\n%s", calls, out)
	}
	got, err := readMemory(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range got {
		if s.PaneID == "wG:pS" && !reflect.DeepEqual(s.Argv, []string{"omni", "panel", "--cada", "30s"}) {
			t.Errorf("it remembers %v for wG:pS, want the one of session.json", s.Argv)
		}
	}
}

func TestAStateFolderThatCannotBeWrittenWarnsButStillRelaunches(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), "not-a-folder")
	if err := os.WriteFile(stateDir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, calls := runComebackWith(t, sampleSession, allowOmni(t), stateDir) // fails the test if comeback exits with an error
	if !strings.Contains(calls, "pane run wG:pS exec omni panel --cada 30s") {
		t.Errorf("it should relaunch the panes:\n%s\n%s", calls, out)
	}
	if !strings.Contains(out, "could not save") {
		t.Errorf("it should warn that it could not save state.json:\n%s", out)
	}
}

func TestAFailedWriteLeavesNoTempFileBehind(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, stateFile), 0o755); err != nil { // state.json cannot be replaced by a file
		t.Fatal(err)
	}
	if err := writeMemory(dir, []Saved{{PaneID: "a:p1", Argv: []string{"omni"}}}); err == nil {
		t.Fatal("want an error when state.json cannot be replaced")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != stateFile {
		t.Errorf("the folder should only have %s, has %v", stateFile, entries)
	}
}

func TestReadMemoryReadsTheFolderOfEachPane(t *testing.T) {
	dir := t.TempDir()
	data := `{"panes":[{"pane_id":"a:p1","label":"x","cwd":"/work/p","argv":["omni","panel"]}]}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readMemory(dir)
	if want := []Saved{{PaneID: "a:p1", Label: "x", Cwd: "/work/p", Argv: []string{"omni", "panel"}}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("readMemory = %+v, err = %v, want %+v", got, err, want)
	}
}

// Whatever panes are saved, reading them back gives the same ones (those with an id and a command, the only ones
// readMemory keeps).
func TestMemoryRoundTripForAnyPanes(t *testing.T) {
	roundTrip := func(ids, labels, cwds []string, argvs [][]string) bool {
		var panes []Saved
		for i, id := range ids {
			s := Saved{PaneID: id, Argv: []string{"omni"}}
			if i < len(labels) {
				s.Label = labels[i]
			}
			if i < len(cwds) {
				s.Cwd = cwds[i]
			}
			if i < len(argvs) && len(argvs[i]) > 0 {
				s.Argv = argvs[i]
			}
			if id != "" {
				panes = append(panes, s)
			}
		}
		dir := t.TempDir()
		if err := writeMemory(dir, panes); err != nil {
			return false
		}
		got, err := readMemory(dir)
		return err == nil && (len(panes) == 0 && len(got) == 0 || reflect.DeepEqual(got, panes))
	}
	if err := quick.Check(roundTrip, &quick.Config{MaxCount: 200}); err != nil {
		t.Error(err)
	}
}
