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
	stateDir, sessionDir := t.TempDir(), t.TempDir()
	memory := sessionMemoryDir(stateDir, sessionDir)
	stale := []Saved{{PaneID: "wX:p1", Label: "gone", Argv: []string{"omni"}}} // no live pane has this id
	if err := writeMemory(memory, stale); err != nil {
		t.Fatal(err)
	}
	out, _ := runComebackWith(t, sessionDir, sampleSession, allowOmni(t), stateDir)
	got, err := readMemory(memory)
	want := []Saved{
		{PaneID: "wF:p2Y", Label: "viewer", Cwd: "/q", Argv: []string{"/usr/bin/omni", "panel"}},
		{PaneID: "wG:pS", Label: "omnitool", Cwd: "/p", Argv: []string{"omni", "panel", "--cada", "30s"}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("state.json has %+v (err = %v), want %+v\n%s", got, err, want, out)
	}
}

func TestSecondRestartRelaunchesFromTheMemory(t *testing.T) {
	stateDir, sessionDir, configDir := t.TempDir(), t.TempDir(), allowOmni(t)
	// First restart: session.json has the commands, and the plugin relaunches and remembers them.
	_, calls := runComebackWith(t, sessionDir, sampleSession, configDir, stateDir)
	if !strings.Contains(calls, "pane run wG:pS exec omni panel --cada 30s") {
		t.Fatalf("the first restart did not relaunch:\n%s", calls)
	}
	// Second restart: herdr saved the session without them (as the relaunched panes were not opened with a command).
	out, calls := runComebackWith(t, sessionDir, sessionWithoutCommands, configDir, stateDir)
	for _, want := range []string{"pane run wG:pS exec omni panel --cada 30s", "pane run wF:p2Y exec /usr/bin/omni panel"} {
		if !strings.Contains(calls, want) {
			t.Errorf("the second restart did not call %q:\n%s\n%s", want, calls, out)
		}
	}
	if !strings.Contains(out, "comeback: 2 launched, 0 skipped, 0 failed\n") {
		t.Errorf("unexpected output:\n%s", out)
	}
	// ... and it still remembers them for the third.
	if got, err := readMemory(sessionMemoryDir(stateDir, sessionDir)); err != nil || len(got) != 2 {
		t.Errorf("after the second restart it remembers %+v (err = %v), want 2 panes", got, err)
	}
}

func TestMemoryDoesNotRelaunchAPaneWhoseLabelChanged(t *testing.T) {
	stateDir, sessionDir := t.TempDir(), t.TempDir()
	memory := sessionMemoryDir(stateDir, sessionDir)
	if err := writeMemory(memory, []Saved{{PaneID: "wG:pS", Label: "was something else", Argv: []string{"omni", "panel"}}}); err != nil {
		t.Fatal(err)
	}
	out, calls := runComebackWith(t, sessionDir, sessionWithoutCommands, allowOmni(t), stateDir)
	if strings.Contains(calls, "pane run") || !strings.Contains(out, `its label is now "omnitool", not "was something else"`) {
		t.Errorf("it should have skipped the pane:\n%s\n%s", calls, out)
	}
}

func TestDryRunDoesNotWriteTheMemory(t *testing.T) {
	stateDir, sessionDir := t.TempDir(), t.TempDir()
	memory := sessionMemoryDir(stateDir, sessionDir)
	runComebackWith(t, sessionDir, sampleSession, allowOmni(t), stateDir, "--dry-run")
	if _, err := os.Stat(filepath.Join(memory, "state.json")); !os.IsNotExist(err) {
		t.Errorf("--dry-run wrote state.json (err = %v)", err)
	}
}

func TestABrokenMemoryDoesNotStopTheRelaunch(t *testing.T) {
	stateDir, sessionDir := t.TempDir(), t.TempDir()
	memory := sessionMemoryDir(stateDir, sessionDir)
	if err := os.MkdirAll(memory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(memory, "state.json"), []byte("{no"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, calls := runComebackWith(t, sessionDir, sampleSession, allowOmni(t), stateDir)
	if !strings.Contains(calls, "pane run wG:pS") || !strings.Contains(out, "state.json") {
		t.Errorf("it should relaunch and warn about state.json:\n%s\n%s", calls, out)
	}
	if got, err := readMemory(memory); err != nil || len(got) != 2 {
		t.Errorf("it should rewrite state.json: %+v, %v", got, err)
	}
}

func TestItListsThePanesOnlyOnce(t *testing.T) {
	for name, stateDir := range map[string]string{"without a state folder": "", "with a state folder": t.TempDir()} {
		_, calls := runComebackWith(t, t.TempDir(), sampleSession, allowOmni(t), stateDir)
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
	stateDir, sessionDir := t.TempDir(), t.TempDir()
	memory := sessionMemoryDir(stateDir, sessionDir)
	old := []Saved{{PaneID: "wG:pS", Label: "omnitool", Argv: []string{"omni", "old-command"}}}
	if err := writeMemory(memory, old); err != nil {
		t.Fatal(err)
	}
	out, calls := runComebackWith(t, sessionDir, sampleSession, allowOmni(t), stateDir)
	if !strings.Contains(calls, "pane run wG:pS exec omni panel --cada 30s") || strings.Contains(calls, "old-command") {
		t.Errorf("it should relaunch with the command of session.json, not the remembered one:\n%s\n%s", calls, out)
	}
	got, err := readMemory(memory)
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
	out, calls := runComebackWith(t, t.TempDir(), sampleSession, allowOmni(t), stateDir) // fails the test if comeback exits with an error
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

// Two sessions whose panes have the same ids and labels, each with its own commands: whichever starts first, each one
// relaunches its own and keeps them for the next time.
func TestEachSessionHasItsOwnMemory(t *testing.T) {
	stateDir, configDir, root := t.TempDir(), allowOmni(t), t.TempDir()
	dirs := map[string]string{"default": filepath.Join(root, "herdr"), "b3": filepath.Join(root, "herdr", "sessions", "b3")}
	for _, name := range []string{"default", "b3"} {
		if err := os.MkdirAll(dirs[name], 0o755); err != nil {
			t.Fatal(err)
		}
		runComebackWith(t, dirs[name], strings.ReplaceAll(sampleSession, `"panel"`, `"panel","`+name+`"`), configDir, stateDir)
	}
	for _, name := range []string{"default", "b3", "b3", "default"} {
		out, calls := runComebackWith(t, dirs[name], sessionWithoutCommands, configDir, stateDir)
		for _, want := range []string{
			"pane run wG:pS exec omni panel " + name + " --cada 30s\n",
			"pane run wF:p2Y exec /usr/bin/omni panel " + name + "\n",
		} {
			if !strings.Contains(calls, want) {
				t.Errorf("session %s did not call %q:\n%s\n%s", name, want, calls, out)
			}
		}
	}
}

// A session with other panes starts in between: the ones of the stopped session are not in it, and stay remembered.
func TestAStoppedSessionKeepsItsMemory(t *testing.T) {
	stateDir, configDir, stopped := t.TempDir(), allowOmni(t), t.TempDir()
	panes := []Saved{{PaneID: "w3:pP", Label: "board", Argv: []string{"omni", "panel"}}} // not in the fake herdr
	if err := writeMemory(sessionMemoryDir(stateDir, stopped), panes); err != nil {
		t.Fatal(err)
	}
	out, _ := runComebackWith(t, t.TempDir(), sampleSession, configDir, stateDir)
	if strings.Contains(out, "w3:pP") {
		t.Errorf("it looked at a pane of another session:\n%s", out)
	}
	if got, err := readMemory(sessionMemoryDir(stateDir, stopped)); err != nil || !reflect.DeepEqual(got, panes) {
		t.Errorf("the stopped session remembers %+v (err = %v), want %+v", got, err, panes)
	}
}

func TestTheSameSessionFolderWrittenAnotherWayIsTheSameMemory(t *testing.T) {
	root := t.TempDir()
	dir, link := filepath.Join(root, "b3"), filepath.Join(root, "link")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	want := sessionMemoryDir("/state", dir)
	for _, same := range []string{dir + "/", link} {
		if got := sessionMemoryDir("/state", same); got != want {
			t.Errorf("sessionMemoryDir(%q) = %q, want %q", same, got, want)
		}
	}
}

// Up to 0.2.1 all the sessions shared one state.json, in the state folder itself.
func TestTheFirstRunTakesItsPanesFromTheSharedMemory(t *testing.T) {
	stateDir, sessionDir, configDir := t.TempDir(), t.TempDir(), allowOmni(t)
	shared := []Saved{
		{PaneID: "w3:pP", Label: "board", Argv: []string{"omni", "panel"}},    // a pane of another session
		{PaneID: "wF:p2Y", Label: "another", Argv: []string{"omni", "panel"}}, // the same id, in another session
		{PaneID: "wG:pS", Label: "omnitool", Cwd: "/p", Argv: []string{"omni", "panel", "--cada", "30s"}},
	}
	if err := writeMemory(stateDir, shared); err != nil {
		t.Fatal(err)
	}
	out, calls := runComebackWith(t, sessionDir, sessionWithoutCommands, configDir, stateDir)
	if !strings.Contains(calls, "pane run wG:pS exec omni panel --cada 30s") || !strings.Contains(out, "comeback: 1 launched, 0 skipped, 0 failed\n") {
		t.Errorf("it should relaunch wG:pS and ignore the other two:\n%s\n%s", calls, out)
	}
	if got, err := readMemory(sessionMemoryDir(stateDir, sessionDir)); err != nil || !reflect.DeepEqual(got, shared[2:]) {
		t.Errorf("the session remembers %+v (err = %v), want %+v", got, err, shared[2:])
	}
	if got, err := readMemory(stateDir); err != nil || !reflect.DeepEqual(got, shared) {
		t.Errorf("the shared state.json has %+v (err = %v), want it untouched for the other sessions", got, err)
	}
}

func TestWithItsOwnMemoryASessionIgnoresTheSharedOne(t *testing.T) {
	stateDir, sessionDir := t.TempDir(), t.TempDir()
	if err := writeMemory(stateDir, []Saved{{PaneID: "wG:pS", Label: "omnitool", Argv: []string{"omni", "old-command"}}}); err != nil {
		t.Fatal(err)
	}
	if err := writeMemory(sessionMemoryDir(stateDir, sessionDir), nil); err != nil { // it has run, with nothing to remember
		t.Fatal(err)
	}
	out, calls := runComebackWith(t, sessionDir, sessionWithoutCommands, allowOmni(t), stateDir)
	if strings.Contains(calls, "pane run") {
		t.Errorf("it relaunched from the shared state.json:\n%s\n%s", calls, out)
	}
}

// A session may be called like herdr's own folder, which is the one of the default session.
func TestTwoSessionFoldersWithTheSameNameDoNotShareTheMemory(t *testing.T) {
	stateDir, configDir := t.TempDir(), allowOmni(t)
	byDefault := filepath.Join(t.TempDir(), "herdr")
	named := filepath.Join(byDefault, "sessions", "herdr")
	if err := os.MkdirAll(named, 0o755); err != nil {
		t.Fatal(err)
	}
	runComebackWith(t, byDefault, strings.ReplaceAll(sampleSession, `"panel"`, `"panel","one"`), configDir, stateDir)
	runComebackWith(t, named, strings.ReplaceAll(sampleSession, `"panel"`, `"panel","two"`), configDir, stateDir)
	for dir, want := range map[string]string{
		byDefault: "pane run wG:pS exec omni panel one --cada 30s\n",
		named:     "pane run wG:pS exec omni panel two --cada 30s\n",
	} {
		if out, calls := runComebackWith(t, dir, sessionWithoutCommands, configDir, stateDir); !strings.Contains(calls, want) {
			t.Errorf("the session of %s did not call %q:\n%s\n%s", dir, want, calls, out)
		}
	}
}

func TestARelativeSessionFolderIsTheSameMemory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "b3")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	want := sessionMemoryDir("/state", dir)
	t.Chdir(root)
	if got := sessionMemoryDir("/state", "b3"); got != want {
		t.Errorf("from its parent folder, sessionMemoryDir(\"b3\") = %q, want %q", got, want)
	}
	t.Chdir(dir)
	if got := sessionMemoryDir("/state", "."); got != want {
		t.Errorf("from the session folder, sessionMemoryDir(\".\") = %q, want %q", got, want)
	}
}

func TestWithoutAStateFolderTheRunWritesNoMemory(t *testing.T) {
	sessionDir, cwd := fakeEnv(t, false), t.TempDir()
	t.Setenv("HERDR_PLUGIN_STATE_DIR", "")
	t.Chdir(cwd)
	if err := run(sessionDir, false); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(cwd); err != nil || len(entries) != 0 {
		t.Errorf("it wrote %v in the current folder (err = %v), want nothing", entries, err)
	}
}

// Whatever the old shared memory has, what a session takes from it is only its live panes, and once saved as its own
// memory the next start recalls the same.
func TestRecallingFromTheSharedMemoryTwiceGivesTheSame(t *testing.T) {
	same := func(ids, labels []string, isLive, renamed []bool) bool {
		var shared, want []Saved
		var live []Pane
		seen := map[string]bool{"": true}
		for i, id := range ids {
			if seen[id] || i >= len(labels) || i >= len(isLive) || i >= len(renamed) {
				continue
			}
			seen[id] = true
			s := Saved{PaneID: id, Label: labels[i], Argv: []string{"omni"}}
			shared = append(shared, s)
			switch {
			case isLive[i] && renamed[i]:
				live = append(live, Pane{ID: id, Label: labels[i] + " renamed"})
			case isLive[i]:
				live = append(live, Pane{ID: id, Label: labels[i]})
				want = append(want, s)
			}
		}
		stateDir := t.TempDir()
		memory := sessionMemoryDir(stateDir, "/herdr/sessions/b3")
		if err := writeMemory(stateDir, shared); err != nil {
			return false
		}
		first, err := recall(memory, stateDir, live)
		if err != nil || !reflect.DeepEqual(first, want) {
			return false
		}
		if err := writeMemory(memory, first); err != nil {
			return false
		}
		second, err := recall(memory, stateDir, live)
		return err == nil && reflect.DeepEqual(second, first)
	}
	if err := quick.Check(same, &quick.Config{MaxCount: 200}); err != nil {
		t.Error(err)
	}
}
