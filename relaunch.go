package main

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
)

// A pane restored a moment ago may still have its shell starting (rc files, prompt setup), which shows as something
// else in the foreground. Relaunch asks again every settlePoll until the shell settles or settleTimeout, counted from
// when it starts, has passed.
const (
	settleTimeout = 10 * time.Second
	settlePoll    = 500 * time.Millisecond
)

// now and sleep are the clock; tests replace them.
var (
	now   = time.Now
	sleep = time.Sleep
)

var shells = map[string]bool{"bash": true, "zsh": true, "sh": true, "dash": true, "fish": true, "ksh": true}

// Result counts what Relaunch has done.
type Result struct{ Launched, Skipped, Failed int }

// Relaunch runs the saved command in each pane of `saved` whose program is in `allowed` (program names, without a
// path) and that is now just a shell: the live pane with the same id and the same label, where nothing else runs.
// If something else is in the foreground it waits up to settleTimeout for the shell to settle before deciding that.
// What already runs, or is not allowed, is skipped (the message names `allowedPath`, the file that allows it); with
// `dryRun` nothing is launched. A failure in one pane does not stop the rest.
func Relaunch(h Herdr, saved []Saved, allowed map[string]bool, dryRun bool, allowedPath string, log io.Writer) (Result, error) {
	var res Result
	deadline := now().Add(settleTimeout)
	live, err := h.Panes()
	if err != nil {
		return res, err
	}
	labels := map[string]string{}
	for _, p := range live {
		labels[p.ID] = p.Label
	}
	for _, s := range saved {
		program := filepath.Base(s.Argv[0])
		skip := func(reason string) {
			res.Skipped++
			fmt.Fprintf(log, "%s (%s): skipped, %s\n", s.PaneID, program, reason)
		}
		if !allowed[program] {
			skip(fmt.Sprintf("not allowed; to allow it, add %q to %s", program, allowedPath))
			continue
		}
		label, alive := labels[s.PaneID]
		if !alive {
			skip("the pane no longer exists")
			continue
		}
		if label != s.Label {
			skip(fmt.Sprintf("its label is now %q, not %q", label, s.Label))
			continue
		}
		info, err := h.Process(s.PaneID)
		for err == nil && !onlyShell(info) && now().Before(deadline) {
			sleep(settlePoll)
			info, err = h.Process(s.PaneID)
		}
		if err != nil {
			res.Failed++
			fmt.Fprintf(log, "%s (%s): %v\n", s.PaneID, program, err)
			continue
		}
		if !onlyShell(info) {
			skip("already running")
			continue
		}
		quote := shellQuote
		if shellName(info) == "fish" {
			quote = fishQuote
		}
		command := "exec " + quote(s.Argv)
		if dryRun {
			res.Launched++
			fmt.Fprintf(log, "%s: would run `%s`\n", s.PaneID, command)
			continue
		}
		if err := h.Run(s.PaneID, command); err != nil {
			res.Failed++
			fmt.Fprintf(log, "%s (%s): %v\n", s.PaneID, program, err)
			continue
		}
		res.Launched++
		fmt.Fprintf(log, "%s: ran `%s`\n", s.PaneID, command)
	}
	return res, nil
}

// onlyShell: the only thing running in the pane is its shell.
func onlyShell(p Process) bool {
	if len(p.Foreground) != 1 || p.Foreground[0].PID != p.ShellPID || len(p.Foreground[0].Argv) == 0 {
		return false
	}
	return shells[shellName(p)]
}

// shellName is the name of the first program in the pane's foreground, like "bash": a login shell is called "-bash".
func shellName(p Process) string {
	return strings.TrimPrefix(filepath.Base(p.Foreground[0].Argv[0]), "-")
}
