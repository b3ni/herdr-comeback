package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// Pane is what `herdr pane list` says about a live pane.
type Pane struct {
	ID    string `json:"pane_id"`
	Label string `json:"label"`
}

// Process is what `herdr pane process-info` says about what runs in a pane.
type Process struct {
	ShellPID   int `json:"shell_pid"`
	Foreground []struct {
		PID  int      `json:"pid"`
		Argv []string `json:"argv"`
	} `json:"foreground_processes"`
}

// Herdr is what the plugin needs from the server; tests replace it.
type Herdr interface {
	Panes() ([]Pane, error)
	Process(pane string) (Process, error)
	Run(pane, command string) error
}

// CLI talks to herdr by running its binary: with HERDR_SOCKET_PATH in the environment, the session is the plugin's.
type CLI struct{ Bin string }

func (c CLI) call(args ...string) ([]byte, error) {
	var out, errb bytes.Buffer
	cmd := exec.Command(c.Bin, args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("herdr %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}

func (c CLI) Panes() ([]Pane, error) {
	out, err := c.call("pane", "list")
	if err != nil {
		return nil, err
	}
	var r struct {
		Result struct {
			Panes []Pane `json:"panes"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("herdr pane list: invalid response: %w", err)
	}
	return r.Result.Panes, nil
}

func (c CLI) Process(pane string) (Process, error) {
	out, err := c.call("pane", "process-info", "--pane", pane)
	if err != nil {
		return Process{}, err
	}
	var r struct {
		Result struct {
			Info Process `json:"process_info"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return Process{}, fmt.Errorf("herdr pane process-info: invalid response: %w", err)
	}
	return r.Result.Info, nil
}

func (c CLI) Run(pane, command string) error {
	_, err := c.call("pane", "run", pane, command)
	return err
}
