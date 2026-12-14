package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Saved is a plugin pane as herdr records it in session.json: with the command it was opened with.
type Saved struct {
	PaneID string   `json:"pane_id"` // the id herdr's CLI uses, like "wG:pS"
	Label  string   `json:"label"`
	Cwd    string   `json:"cwd"`
	Argv   []string `json:"argv"`
}

type sessionJSON struct {
	Version    int `json:"version"`
	Workspaces []struct {
		ID          string         `json:"id"`
		PaneNumbers map[string]int `json:"public_pane_numbers"`
		Tabs        []struct {
			Panes map[string]struct {
				Cwd        string   `json:"cwd"`
				Label      string   `json:"label"`
				LaunchArgv []string `json:"launch_argv"`
			} `json:"panes"`
		} `json:"tabs"`
	} `json:"workspaces"`
}

// ReadSaved gets from session.json the panes herdr opened with a command (`launch_argv`), sorted by id. It only reads
// version 3, herdr 0.9.5's: with another one it fails, so that nothing is launched from a format it does not know.
func ReadSaved(data []byte) ([]Saved, error) {
	var s sessionJSON
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("session.json is not valid JSON: %w", err)
	}
	if s.Version != 3 {
		return nil, fmt.Errorf("session.json is version %d, and herdr-comeback only reads version 3 (herdr 0.9.5)", s.Version)
	}
	var res []Saved
	for _, w := range s.Workspaces {
		for _, t := range w.Tabs {
			for key, p := range t.Panes {
				if len(p.LaunchArgv) == 0 {
					continue
				}
				n, ok := w.PaneNumbers[key]
				if !ok || n < 1 {
					continue
				}
				res = append(res, Saved{
					PaneID: w.ID + ":p" + publicNumber(n),
					Label:  p.Label,
					Cwd:    p.Cwd,
					Argv:   p.LaunchArgv,
				})
			}
		}
	}
	sort.Slice(res, func(i, j int) bool { return res[i].PaneID < res[j].PaneID })
	return res, nil
}

const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ" // Crockford's base 32: no I, L, O or U

// publicNumber writes a pane's public number as herdr does in its id: Crockford's base 32, without leading zeros
// (13 → "D", 25 → "S", 94 → "2Y"). Checked against herdr 0.9.5's ids.
func publicNumber(n int) string {
	var b []byte
	for ; n > 0; n /= 32 {
		b = append(b, alphabet[n%32])
	}
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	return string(b)
}

// shellQuote writes the command for a POSIX shell: each argument in single quotes if it needs them.
func shellQuote(argv []string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		if a != "" && strings.Trim(a, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_@%+=:,./-") == "" {
			parts[i] = a
			continue
		}
		parts[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(parts, " ")
}

// fishQuote writes the command for fish, where a backslash is an escape inside single quotes too: each argument in
// single quotes, with `\` and `'` written as `\\` and `\'`.
func fishQuote(argv []string) string {
	esc := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = "'" + esc.Replace(a) + "'"
	}
	return strings.Join(parts, " ")
}
