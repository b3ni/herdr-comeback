# herdr-comeback

A [herdr](https://herdr.dev) plugin that, when the herdr server starts again, relaunches the program that was running
in each plugin pane.

## The problem

When the herdr server stops (`herdr server stop`, a reboot), the processes in its panes die. When it starts again, herdr
restores the workspaces, tabs, panes, working directories and labels, but a pane that a plugin opened with a program
comes back as an empty shell. herdr does record the command of each plugin pane in `session.json`, as its
`launch_argv` (like `["lazygit"]`), but it does not use it when it restores the session.

## What it does

It runs once each time the server starts (a `[[startup]]` command, when herdr has already restored the session), and
whenever you ask for it with the action **Relaunch the plugin panes** (`relaunch`). For each plugin pane in
`session.json`:

1. It finds the live pane with the same id and the same label. If there is none, it skips it.
2. If the program is listed in `allowed.txt` and the only thing running in the pane is its shell, it types
   `exec <command>` into the pane with `herdr pane run`. With `exec`, the pane closes when the program exits, as the
   original did.

Anything else is skipped, with a line that says why. Running it again is safe: a pane that already runs something is
left alone. It keeps no state of its own.

To see what it would launch without launching anything, use the action **Relaunch the plugin panes (dry run)**
(`relaunch-dry-run`), which runs it with `--dry-run`. From the command line:

```sh
herdr plugin action invoke herdr-comeback.relaunch-dry-run
herdr plugin action invoke herdr-comeback.relaunch
```

## Install

```sh
herdr plugin install b3ni/herdr-comeback
```

herdr runs `scripts/install.sh`, which downloads the binary of the plugin's version for your platform (Linux or macOS,
amd64 or arm64) from its GitHub release and checks its SHA-256: you do not need Go. Only if that fails (no network, or
no binary for your platform) does it build it with [Go](https://go.dev), if you have it in your `PATH`.

To update it:

```sh
herdr plugin update
```

## Configure

The plugin relaunches only the programs listed in `allowed.txt`, in its config folder:

```sh
herdr plugin config-dir herdr-comeback
```

The first time it runs, it creates `allowed.txt` with only comments, so nothing is relaunched until you add a program.
Write one program name per line, without its path (`lazygit`, not `/usr/bin/lazygit`); lines starting with `#` are
ignored. For example:

```text
# Programs that herdr-comeback relaunches
lazygit
btop
```

When it skips a pane because its program is not allowed, the message names the program and the path of `allowed.txt`.

## Security

The plugin types commands into live panes, so it is careful about what it touches:

- It only relaunches programs listed in `allowed.txt`, which is empty until you fill it. It checks only the program's
  name, not its arguments: do not list shells or launchers (`sh`, `bash`, `env`, `python`…), or any saved command that
  starts with them will run.
- It only types into a pane where the only thing running is the shell (`bash`, `zsh`, `sh`, `dash`, `fish` or
  `ksh`), and whose id and label match the saved pane. A pane where you are running something else is left alone.
- It runs the command exactly as herdr saved it in `session.json`, with its arguments quoted for the pane's shell
  (POSIX shells or `fish`).

## Limitations

- It reads `session.json` in the format of herdr 0.9.5 (version 3), which is not a stable herdr API. If a later herdr
  writes another version, the plugin stops with an error and launches nothing.
- Tested with herdr 0.9.5.
- Linux and macOS only.
- It does not create panes or change the layout: it only fills in the panes that herdr restored.
- A pane that herdr no longer has with the same id and label is not relaunched.
