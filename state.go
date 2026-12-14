package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
)

// herdr only keeps the `launch_argv` of the panes opened since the last restart, so a pane that was restored or
// relaunched loses it in session.json. The plugin therefore remembers the command of each pane in state.json, in its
// state folder, and uses it when session.json no longer has it.
const stateFile = "state.json"

type stateJSON struct {
	Panes []Saved `json:"panes"`
}

// readMemory reads the panes remembered in `dir`, the plugin's state folder. Without a folder, or without state.json
// yet, there is nothing. An entry without an id or a command is dropped: it could not be relaunched.
func readMemory(dir string) ([]Saved, error) {
	if dir == "" {
		return nil, nil
	}
	data, err := os.ReadFile(filepath.Join(dir, stateFile))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s stateJSON
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	var res []Saved
	for _, p := range s.Panes {
		if p.PaneID != "" && len(p.Argv) > 0 {
			res = append(res, p)
		}
	}
	return res, nil
}

// writeMemory saves the panes in `dir`, creating it if needed; without a folder it does nothing. The file is replaced
// whole, so a failure leaves the previous one.
func writeMemory(dir string, panes []Saved) error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(stateJSON{Panes: panes}, "", "  ")
	if err != nil {
		return err
	}
	// A temp file of its own (created 0600: the commands may carry secrets), so two runs at once, the startup one and
	// the manual action, do not write the same one.
	f, err := os.CreateTemp(dir, stateFile+".*")
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, stateFile)); err != nil {
		os.Remove(f.Name())
		return err
	}
	return nil
}

// mergeSaved joins the remembered panes with the ones session.json has now, sorted by id: for the same id, what
// session.json says is newer.
func mergeSaved(remembered, fromSession []Saved) []Saved {
	byID := map[string]Saved{}
	for _, list := range [][]Saved{remembered, fromSession} {
		for _, s := range list {
			byID[s.PaneID] = s
		}
	}
	res := make([]Saved, 0, len(byID))
	for _, s := range byID {
		res = append(res, s)
	}
	sort.Slice(res, func(i, j int) bool { return res[i].PaneID < res[j].PaneID })
	return res
}

// keepLive drops the panes that are not alive, so an id herdr reuses for another pane does not inherit the command.
func keepLive(saved []Saved, live []Pane) []Saved {
	alive := map[string]bool{}
	for _, p := range live {
		alive[p.ID] = true
	}
	var res []Saved
	for _, s := range saved {
		if alive[s.PaneID] {
			res = append(res, s)
		}
	}
	return res
}
