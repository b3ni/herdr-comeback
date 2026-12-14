package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The shape of herdr 0.9.5's session.json (what matters of it): internal pane keys and their public number.
const sampleSession = `{"version":3,"workspaces":[
 {"id":"wG","public_pane_numbers":{"24":1,"26":13,"31":25},"tabs":[
   {"panes":{"24":{"cwd":"/p","label":"Mixed"},"31":{"cwd":"/p","label":"omnitool","launch_argv":["omni","panel","--cada","30s"]}}},
   {"panes":{"26":{"cwd":"/p","label":"omnitool"}}}]},
 {"id":"wF","public_pane_numbers":{"20":94},"tabs":[
   {"panes":{"20":{"cwd":"/q","label":"viewer","launch_argv":["/usr/bin/omni","panel"]}}}]}]}`

func TestPublicNumber(t *testing.T) {
	// (number, id) pairs taken from herdr 0.9.5: wG:pS, wG:pD, w3:pE, wF:p2Y.
	for n, want := range map[int]string{1: "1", 9: "9", 13: "D", 14: "E", 25: "S", 31: "Z", 32: "10", 94: "2Y"} {
		if got := publicNumber(n); got != want {
			t.Errorf("publicNumber(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestReadSaved(t *testing.T) {
	got, err := ReadSaved([]byte(sampleSession))
	if err != nil {
		t.Fatal(err)
	}
	want := []Saved{
		{PaneID: "wF:p2Y", Label: "viewer", Cwd: "/q", Argv: []string{"/usr/bin/omni", "panel"}},
		{PaneID: "wG:pS", Label: "omnitool", Cwd: "/p", Argv: []string{"omni", "panel", "--cada", "30s"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ReadSaved = %+v, want %+v", got, want)
	}
}

func TestReadSavedInvalidJSON(t *testing.T) {
	if _, err := ReadSaved([]byte("{no")); err == nil {
		t.Error("want an error with broken JSON")
	}
}

func TestReadSavedOnlyReadsVersion3(t *testing.T) {
	for _, data := range []string{
		strings.Replace(sampleSession, `"version":3`, `"version":4`, 1),
		strings.Replace(sampleSession, `"version":3,`, ``, 1),
	} {
		_, err := ReadSaved([]byte(data))
		if err == nil || !strings.Contains(err.Error(), "version 3") {
			t.Errorf("err = %v, want one that says it reads version 3", err)
		}
	}
}

func TestShellQuote(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"omni", "panel", "--cada", "30s"}, "omni panel --cada 30s"},
		{[]string{"echo", "a b", ""}, "echo 'a b' ''"},
		{[]string{"echo", "it's", "$HOME;ls"}, `echo 'it'\''s' '$HOME;ls'`},
	} {
		if got := shellQuote(c.in); got != c.want {
			t.Errorf("shellQuote(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFishQuote(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"omni", "panel"}, `'omni' 'panel'`},
		{[]string{"echo", "a b", ""}, `'echo' 'a b' ''`},
		{[]string{"grep", `C:\`, "it's", "$HOME;ls"}, `'grep' 'C:\\' 'it\'s' '$HOME;ls'`},
	} {
		if got := fishQuote(c.in); got != c.want {
			t.Errorf("fishQuote(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// fake is a test Herdr: live panes, what runs in each one and what has been run.
type fake struct {
	panes     []Pane
	processes map[string]Process
	ran       map[string]string
	fails     map[string]error
	later     map[string][]Process
	calls     map[string]int
}

// By default no test waits for real: the clock only moves when Relaunch sleeps.
func init() { useClock(new(time.Duration)) }

func useClock(elapsed *time.Duration) {
	start := time.Now()
	now = func() time.Time { return start.Add(*elapsed) }
	sleep = func(d time.Duration) { *elapsed += d }
}

// useFakeClock makes Relaunch wait on a clock that only moves when it sleeps, so a test does not wait for real.
func useFakeClock(t *testing.T) *time.Duration {
	t.Helper()
	elapsed := new(time.Duration)
	origNow, origSleep := now, sleep
	useClock(elapsed)
	t.Cleanup(func() { now, sleep = origNow, origSleep })
	return elapsed
}

func (f *fake) Panes() ([]Pane, error) { return f.panes, nil }

// Process gives what runs in the pane; if the pane has a `later` list, each call takes the next of its answers (the
// last one repeats), as a shell that is still starting does.
func (f *fake) Process(p string) (Process, error) {
	if l := f.later[p]; len(l) > 0 {
		f.calls[p]++
		return l[min(f.calls[p], len(l))-1], nil
	}
	return f.processes[p], nil
}
func (f *fake) Run(p, command string) error {
	if err := f.fails[p]; err != nil {
		return err
	}
	if f.ran == nil {
		f.ran = map[string]string{}
	}
	f.ran[p] = command
	return nil
}

func process(pid int, argv ...string) Process {
	var p Process
	p.ShellPID = pid
	p.Foreground = append(p.Foreground, struct {
		PID  int      `json:"pid"`
		Argv []string `json:"argv"`
	}{pid, argv})
	return p
}

var onlyOmni = map[string]bool{"omni": true}

const testAllowedPath = "/cfg/allowed.txt"

func savedOmni(id string) Saved {
	return Saved{PaneID: id, Label: "omnitool", Argv: []string{"omni", "panel", "--cada", "30s"}}
}

func TestRelaunchesAnEmptyShell(t *testing.T) {
	h := &fake{panes: []Pane{{"wG:pS", "omnitool"}}, processes: map[string]Process{"wG:pS": process(10, "/bin/bash")}}
	var log bytes.Buffer
	res, err := Relaunch(h, []Saved{savedOmni("wG:pS")}, onlyOmni, false, testAllowedPath, &log)
	if err != nil || res != (Result{Launched: 1}) {
		t.Fatalf("res = %+v, err = %v\n%s", res, err, log.String())
	}
	if got := h.ran["wG:pS"]; got != "exec omni panel --cada 30s" {
		t.Errorf("ran %q", got)
	}
	if want := "wG:pS: ran `exec omni panel --cada 30s`\n"; log.String() != want {
		t.Errorf("log = %q, want %q", log.String(), want)
	}
}

func TestRelaunchesAPaneWhoseShellIsStillStarting(t *testing.T) {
	useFakeClock(t)
	h := &fake{
		panes: []Pane{{"wG:pS", "omnitool"}},
		later: map[string][]Process{"wG:pS": {process(10, "/usr/bin/starship"), process(10, "/usr/bin/starship"), process(10, "/bin/bash")}},
		calls: map[string]int{},
	}
	var log bytes.Buffer
	res, err := Relaunch(h, []Saved{savedOmni("wG:pS")}, onlyOmni, false, testAllowedPath, &log)
	if err != nil || res != (Result{Launched: 1}) {
		t.Fatalf("res = %+v, err = %v\n%s", res, err, log.String())
	}
	if got := h.ran["wG:pS"]; got != "exec omni panel --cada 30s" {
		t.Errorf("ran %q", got)
	}
}

func TestSkipsAPaneThatKeepsRunningSomethingElseAfterTheWait(t *testing.T) {
	elapsed := useFakeClock(t)
	h := &fake{
		panes: []Pane{{"a:p1", "omnitool"}},
		later: map[string][]Process{"a:p1": {process(10, "omni", "panel")}},
		calls: map[string]int{},
	}
	var log bytes.Buffer
	res, err := Relaunch(h, []Saved{savedOmni("a:p1")}, onlyOmni, false, testAllowedPath, &log)
	if err != nil || res != (Result{Skipped: 1}) || len(h.ran) != 0 {
		t.Fatalf("res = %+v, err = %v, ran = %v\n%s", res, err, h.ran, log.String())
	}
	if h.calls["a:p1"] < 2 || *elapsed < settleTimeout || *elapsed > settleTimeout+settlePoll {
		t.Errorf("process-info called %d times over %v, want it retried until %v", h.calls["a:p1"], *elapsed, settleTimeout)
	}
	if !strings.Contains(log.String(), "skipped, already running") {
		t.Errorf("the log does not say it was skipped as already running:\n%s", log.String())
	}
}

func TestRelaunchesWithALoginShell(t *testing.T) {
	h := &fake{panes: []Pane{{"wG:pS", "omnitool"}}, processes: map[string]Process{"wG:pS": process(10, "-bash")}}
	res, _ := Relaunch(h, []Saved{savedOmni("wG:pS")}, onlyOmni, false, testAllowedPath, &bytes.Buffer{})
	if res.Launched != 1 {
		t.Errorf("res = %+v", res)
	}
}

func TestRelaunchesInFishWithFishQuotes(t *testing.T) {
	h := &fake{panes: []Pane{{"wG:pS", "grep"}}, processes: map[string]Process{"wG:pS": process(10, "/usr/bin/fish")}}
	saved := Saved{PaneID: "wG:pS", Label: "grep", Argv: []string{"grep", `a\b`}}
	res, err := Relaunch(h, []Saved{saved}, map[string]bool{"grep": true}, false, testAllowedPath, &bytes.Buffer{})
	if err != nil || res != (Result{Launched: 1}) {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if got, want := h.ran["wG:pS"], `exec 'grep' 'a\\b'`; got != want {
		t.Errorf("ran %q, want %q", got, want)
	}
}

func TestSkipsWhatItMustNotTouch(t *testing.T) {
	bash := process(10, "/bin/bash")
	for name, c := range map[string]struct {
		h        *fake
		s        Saved
		contains string
	}{
		"omni already running": {
			&fake{panes: []Pane{{"a:p1", "omnitool"}}, processes: map[string]Process{"a:p1": process(10, "omni", "panel")}},
			savedOmni("a:p1"), "skipped, already running"},
		"something runs under the shell": {
			&fake{panes: []Pane{{"a:p1", "omnitool"}}, processes: map[string]Process{"a:p1": {ShellPID: 10, Foreground: append(bash.Foreground, bash.Foreground[0])}}},
			savedOmni("a:p1"), "skipped, already running"},
		"the pane no longer exists": {
			&fake{processes: map[string]Process{}},
			savedOmni("a:p1"), "skipped, the pane no longer exists"},
		"another label": {
			&fake{panes: []Pane{{"a:p1", "other"}}, processes: map[string]Process{"a:p1": bash}},
			savedOmni("a:p1"), `skipped, its label is now "other", not "omnitool"`},
		"not allowed": {
			&fake{panes: []Pane{{"a:p1", "omnitool"}}, processes: map[string]Process{"a:p1": bash}},
			Saved{PaneID: "a:p1", Label: "omnitool", Argv: []string{"lazygit"}}, `a:p1 (lazygit): skipped, not allowed; to allow it, add "lazygit" to /cfg/allowed.txt`},
	} {
		t.Run(name, func(t *testing.T) {
			var log bytes.Buffer
			res, err := Relaunch(c.h, []Saved{c.s}, onlyOmni, false, testAllowedPath, &log)
			if err != nil || res != (Result{Skipped: 1}) || len(c.h.ran) != 0 {
				t.Fatalf("res = %+v, err = %v, ran = %v", res, err, c.h.ran)
			}
			if !strings.Contains(log.String(), c.contains) {
				t.Errorf("the log does not say %q:\n%s", c.contains, log.String())
			}
		})
	}
}

func TestAllowedByNameWithoutPath(t *testing.T) {
	h := &fake{panes: []Pane{{"a:p1", "viewer"}}, processes: map[string]Process{"a:p1": process(10, "zsh")}}
	s := Saved{PaneID: "a:p1", Label: "viewer", Argv: []string{"/usr/local/bin/omni", "panel"}}
	if res, _ := Relaunch(h, []Saved{s}, onlyOmni, false, testAllowedPath, &bytes.Buffer{}); res.Launched != 1 {
		t.Errorf("res = %+v", res)
	}
}

func TestDryRunLaunchesNothing(t *testing.T) {
	h := &fake{panes: []Pane{{"a:p1", "omnitool"}}, processes: map[string]Process{"a:p1": process(10, "bash")}}
	var log bytes.Buffer
	res, _ := Relaunch(h, []Saved{savedOmni("a:p1")}, onlyOmni, true, testAllowedPath, &log)
	if res.Launched != 1 || len(h.ran) != 0 || !strings.Contains(log.String(), "would run") {
		t.Errorf("res = %+v, ran = %v, log %q", res, h.ran, log.String())
	}
}

func TestOneFailureDoesNotStopTheRest(t *testing.T) {
	bash := process(10, "bash")
	h := &fake{
		panes:     []Pane{{"a:p1", "omnitool"}, {"a:p2", "omnitool"}},
		processes: map[string]Process{"a:p1": bash, "a:p2": bash},
		fails:     map[string]error{"a:p1": errors.New("boom")},
	}
	res, err := Relaunch(h, []Saved{savedOmni("a:p1"), savedOmni("a:p2")}, onlyOmni, false, testAllowedPath, &bytes.Buffer{})
	if err != nil || res != (Result{Launched: 1, Failed: 1}) || h.ran["a:p2"] == "" {
		t.Errorf("res = %+v, err = %v, ran = %v", res, err, h.ran)
	}
}

func TestParseAllowed(t *testing.T) {
	got := parseAllowed("# nothing\n\nomni\n  lazygit  \n")
	if !reflect.DeepEqual(got, map[string]bool{"omni": true, "lazygit": true}) {
		t.Errorf("got %v", got)
	}
}

func TestCreatesAllowedWithOnlyComments(t *testing.T) {
	dir := t.TempDir()
	allowed, err := readAllowed(dir)
	if err != nil || len(allowed) != 0 {
		t.Fatalf("allowed = %v, err = %v", allowed, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "allowed.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if !strings.HasPrefix(l, "#") {
			t.Errorf("allowed.txt has a line that is not a comment: %q", l)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "permitidos.txt")); !os.IsNotExist(err) {
		t.Errorf("it created permitidos.txt (err = %v)", err)
	}
}

func TestReadsAllowed(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "allowed.txt"), []byte("# mine\nlazygit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if allowed, err := readAllowed(dir); err != nil || !reflect.DeepEqual(allowed, map[string]bool{"lazygit": true}) {
		t.Errorf("allowed = %v, err = %v", allowed, err)
	}
}

func TestWithoutConfigDirNothingIsAllowed(t *testing.T) {
	if allowed, err := readAllowed(""); err != nil || len(allowed) != 0 {
		t.Errorf("allowed = %v, err = %v", allowed, err)
	}
}

func TestAllowedPath(t *testing.T) {
	if got, want := allowedPath("/cfg"), "/cfg/allowed.txt"; got != want {
		t.Errorf("allowedPath(%q) = %q, want %q", "/cfg", got, want)
	}
	if got, want := allowedPath(""), "$HERDR_PLUGIN_CONFIG_DIR/allowed.txt"; got != want {
		t.Errorf("allowedPath(%q) = %q, want %q", "", got, want)
	}
}

func TestNotAllowedNamesTheProgramWithoutItsPath(t *testing.T) {
	h := &fake{panes: []Pane{{"a:p1", "git"}}, processes: map[string]Process{"a:p1": process(10, "bash")}}
	s := Saved{PaneID: "a:p1", Label: "git", Argv: []string{"/usr/bin/lazygit"}}
	var log bytes.Buffer
	Relaunch(h, []Saved{s}, onlyOmni, false, testAllowedPath, &log)
	if want := "a:p1 (lazygit): skipped, not allowed; to allow it, add \"lazygit\" to /cfg/allowed.txt\n"; log.String() != want {
		t.Errorf("log = %q, want %q", log.String(), want)
	}
}

// failingHerdr is a fake whose live-pane list or process info fails.
type failingHerdr struct {
	*fake
	panesErr, processErr error
}

func (f failingHerdr) Panes() ([]Pane, error) {
	if f.panesErr != nil {
		return nil, f.panesErr
	}
	return f.fake.Panes()
}

func (f failingHerdr) Process(p string) (Process, error) {
	if f.processErr != nil {
		return Process{}, f.processErr
	}
	return f.fake.Process(p)
}

func TestSkipsAShellThatIsNotThePanesShell(t *testing.T) {
	// A bash is in the foreground, but it is not the pane's shell (pid 10): something started it, so it is not empty.
	h := &fake{panes: []Pane{{"a:p1", "omnitool"}}, processes: map[string]Process{"a:p1": {ShellPID: 10, Foreground: []struct {
		PID  int      `json:"pid"`
		Argv []string `json:"argv"`
	}{{PID: 11, Argv: []string{"bash"}}}}}}
	var log bytes.Buffer
	res, err := Relaunch(h, []Saved{savedOmni("a:p1")}, onlyOmni, false, testAllowedPath, &log)
	if err != nil || res != (Result{Skipped: 1}) || len(h.ran) != 0 {
		t.Errorf("res = %+v, err = %v, ran = %v\n%s", res, err, h.ran, log.String())
	}
}

func TestSkipsAPaneWhoseForegroundHasNoArgv(t *testing.T) {
	h := &fake{panes: []Pane{{"a:p1", "omnitool"}}, processes: map[string]Process{"a:p1": process(10)}}
	var log bytes.Buffer
	res, err := Relaunch(h, []Saved{savedOmni("a:p1")}, onlyOmni, false, testAllowedPath, &log)
	if err != nil || res != (Result{Skipped: 1}) || len(h.ran) != 0 {
		t.Errorf("res = %+v, err = %v, ran = %v\n%s", res, err, h.ran, log.String())
	}
}

func TestAProcessInfoErrorCountsAsAFailureAndTheRestGoOn(t *testing.T) {
	bash := process(10, "bash")
	h := failingHerdr{
		fake:       &fake{panes: []Pane{{"a:p1", "omnitool"}}, processes: map[string]Process{"a:p1": bash}},
		processErr: errors.New("no process info"),
	}
	var log bytes.Buffer
	res, err := Relaunch(h, []Saved{savedOmni("a:p1"), savedOmni("a:p2")}, onlyOmni, false, testAllowedPath, &log)
	if err != nil || res.Failed != 1 || res.Skipped != 1 || res.Launched != 0 || len(h.ran) != 0 {
		t.Errorf("res = %+v, err = %v, ran = %v\n%s", res, err, h.ran, log.String())
	}
	if want := "a:p1 (omni): no process info\n"; !strings.Contains(log.String(), want) {
		t.Errorf("the log does not say %q:\n%s", want, log.String())
	}
}

func TestRelaunchFailsIfItCannotListThePanes(t *testing.T) {
	h := failingHerdr{fake: &fake{}, panesErr: errors.New("no server")}
	res, err := Relaunch(h, []Saved{savedOmni("a:p1")}, onlyOmni, false, testAllowedPath, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "no server") || res != (Result{}) {
		t.Errorf("res = %+v, err = %v", res, err)
	}
}

func TestReadSavedSkipsPanesWithoutAPublicNumber(t *testing.T) {
	for _, numbers := range []string{`{}`, `{"1":0}`, `{"1":-3}`, `{"2":5}`} {
		data := `{"version":3,"workspaces":[{"id":"wG","public_pane_numbers":` + numbers + `,"tabs":[{"panes":{"1":{"label":"x","launch_argv":["omni"]}}}]}]}`
		if got, err := ReadSaved([]byte(data)); err != nil || len(got) != 0 {
			t.Errorf("public_pane_numbers %s: got %+v, err = %v, want no panes", numbers, got, err)
		}
	}
}

func TestTheWaitForShellsToSettleIsCountedOnceForAllThePanes(t *testing.T) {
	elapsed := useFakeClock(t)
	h := &fake{
		panes: []Pane{{"a:p1", "omnitool"}, {"a:p2", "omnitool"}},
		later: map[string][]Process{"a:p1": {process(10, "omni", "panel")}, "a:p2": {process(10, "omni", "panel")}},
		calls: map[string]int{},
	}
	res, err := Relaunch(h, []Saved{savedOmni("a:p1"), savedOmni("a:p2")}, onlyOmni, false, testAllowedPath, &bytes.Buffer{})
	if err != nil || res != (Result{Skipped: 2}) {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if *elapsed != settleTimeout {
		t.Errorf("it waited %v in total, want exactly %v for both panes together", *elapsed, settleTimeout)
	}
}

func TestAProcessInfoErrorIsNotRetried(t *testing.T) {
	elapsed := useFakeClock(t)
	h := failingHerdr{
		fake:       &fake{panes: []Pane{{"a:p1", "omnitool"}}},
		processErr: errors.New("no process info"),
	}
	res, err := Relaunch(h, []Saved{savedOmni("a:p1")}, onlyOmni, false, testAllowedPath, &bytes.Buffer{})
	if err != nil || res.Failed != 1 {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if *elapsed != 0 {
		t.Errorf("it waited %v after an error, want it to fail at once", *elapsed)
	}
}
