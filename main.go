// comeback: a herdr plugin that, when the session is restored, relaunches the program of the plugin panes.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const defaultAllowed = `# Programs that herdr-comeback relaunches: one name per line, without a path (like lazygit, not
# /usr/bin/lazygit). A plugin pane is relaunched only if its program is listed here and herdr
# restored it as an empty shell. Lines starting with # are ignored. By default, nothing is relaunched.
`

func main() {
	dryRun := flag.Bool("dry-run", false, "show what it would launch, without launching it")
	session := flag.String("session", "", "herdr's session folder (default: the one of the HERDR_SOCKET_PATH socket)")
	flag.Parse()
	if err := run(*session, *dryRun); err != nil {
		fmt.Fprintln(os.Stderr, "comeback:", err)
		os.Exit(1)
	}
}

func run(sessionDir string, dryRun bool) error {
	if sessionDir == "" {
		socket := os.Getenv("HERDR_SOCKET_PATH")
		if socket == "" {
			return fmt.Errorf("HERDR_SOCKET_PATH (or --session) is missing: run it from herdr")
		}
		sessionDir = filepath.Dir(socket)
	}
	data, err := os.ReadFile(filepath.Join(sessionDir, "session.json"))
	if err != nil {
		return err
	}
	saved, err := ReadSaved(data)
	if err != nil {
		return err
	}
	configDir := os.Getenv("HERDR_PLUGIN_CONFIG_DIR")
	allowed, err := readAllowed(configDir)
	if err != nil {
		return err
	}
	bin := os.Getenv("HERDR_BIN_PATH")
	if bin == "" {
		bin = "herdr"
	}
	herdr := &listOnce{Herdr: CLI{Bin: bin}}
	live, err := herdr.Panes()
	if err != nil {
		return err
	}
	stateDir := os.Getenv("HERDR_PLUGIN_STATE_DIR")
	memoryDir := sessionMemoryDir(stateDir, sessionDir)
	remembered, err := recall(memoryDir, stateDir, live)
	if err != nil {
		fmt.Fprintf(os.Stderr, "comeback: ignoring %v\n", err)
	}
	saved = mergeSaved(remembered, saved)
	res, err := Relaunch(herdr, saved, allowed, dryRun, allowedPath(configDir), os.Stdout)
	if err != nil {
		return err
	}
	if !dryRun {
		remember(herdr, memoryDir, saved)
	}
	launched := "launched"
	if dryRun {
		launched = "would launch"
	}
	fmt.Printf("comeback: %d %s, %d skipped, %d failed\n", res.Launched, launched, res.Skipped, res.Failed)
	if res.Failed > 0 {
		return fmt.Errorf("%d panes could not be relaunched", res.Failed)
	}
	return nil
}

// listOnce asks herdr for the live panes only the first time: recall, Relaunch and remember use the same list.
type listOnce struct {
	Herdr
	panes []Pane
	done  bool
}

func (l *listOnce) Panes() ([]Pane, error) {
	if !l.done {
		panes, err := l.Herdr.Panes()
		if err != nil {
			return nil, err
		}
		l.panes, l.done = panes, true
	}
	return l.panes, nil
}

// remember saves the command of the panes that are alive, for the next restart. A failure only warns: the panes are
// already relaunched, and the memory must never stop that.
func remember(h Herdr, memoryDir string, saved []Saved) {
	if memoryDir == "" {
		return
	}
	live, err := h.Panes()
	if err == nil {
		err = writeMemory(memoryDir, keepLive(saved, live))
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "comeback: could not save %s: %v\n", filepath.Join(memoryDir, stateFile), err)
	}
}

// readAllowed reads allowed.txt from the plugin's config folder and, if it does not exist, creates it with just the
// comments that explain it. Without a config folder (by hand, outside herdr), nothing is allowed.
func readAllowed(configDir string) (map[string]bool, error) {
	text := ""
	if configDir != "" {
		path := allowedPath(configDir)
		data, err := os.ReadFile(path)
		switch {
		case err == nil:
			text = string(data)
		case os.IsNotExist(err):
			if err := os.WriteFile(path, []byte(defaultAllowed), 0o644); err != nil {
				return nil, err
			}
		default:
			return nil, err
		}
	}
	return parseAllowed(text), nil
}

// allowedPath is the path of allowed.txt, as the messages show it: without a config folder, the variable that names it.
func allowedPath(configDir string) string {
	if configDir == "" {
		return "$HERDR_PLUGIN_CONFIG_DIR/allowed.txt"
	}
	return filepath.Join(configDir, "allowed.txt")
}

func parseAllowed(text string) map[string]bool {
	res := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l != "" && !strings.HasPrefix(l, "#") {
			res[l] = true
		}
	}
	return res
}
