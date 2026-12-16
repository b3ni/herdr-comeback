# Changelog

## 0.2.2

- With several herdr sessions, each one now remembers the commands of its own panes. Until now they shared one memory, so starting a session made the plugin forget the panes of the others (which then came back as empty shells), and it could run in one session a command remembered for another. After updating, each session recovers its panes from the old shared memory the first time it starts. `allowed.txt` is still shared by all of them.

## 0.2.1

- A pane whose shell is still starting when the server comes back (a slow `.bashrc`, for instance) is no longer skipped as "already running": the plugin checks again for up to 10 seconds and relaunches the program once only the shell is left.
- A pane is now relaunched on every restart of herdr, not only the first one. herdr only keeps the command of the panes opened since the last restart, so the plugin now remembers the command of each pane (in `state.json`, in its state folder) and uses it when herdr no longer has it. Panes that no longer exist are forgotten.

## 0.2.0

- The plugin speaks English: messages, option help, the manifest and the code. The options are now `--dry-run` and `--session`, and the actions `relaunch` and `relaunch-dry-run`.
- The list of programs to relaunch is now `allowed.txt` in the plugin's config folder. When it does not exist it is created with only comments that explain the format, so nothing is relaunched until you add a program. If you had a `permitidos.txt`, rename it to `allowed.txt`.
- When a pane is skipped because its program is not allowed, the message tells you how to allow it: add its name to `allowed.txt`, with the file's path.
- A README in English: the problem the plugin solves, what it does and when, how to install, update and configure it (`allowed.txt`), what it touches for safety and its limitations.
- The plugin is released under the MIT license.
- In a pane whose shell is `fish`, the command is now quoted for fish, so arguments with a backslash or a quote reach the program intact.
- If `session.json` is not version 3 (herdr 0.9.5's format), the plugin stops with an error and launches nothing, instead of guessing.
- With `--dry-run`, the summary now says how many panes it "would launch".
- Installing the plugin no longer needs Go: `herdr plugin install` downloads the binary of the plugin's version for your platform (Linux or macOS, amd64 or arm64) from its GitHub release and checks its SHA-256. Only if that fails (no network, or no binary for your platform) does it build it with Go, if you have it; otherwise it stops with an error that says what failed.
- Each version is published as a GitHub release with those binaries, their `checksums.txt` and its changelog as notes.
- Every version of the plugin is now published on GitHub, so you can install it with `herdr plugin install b3ni/herdr-comeback`: each release is a single commit on `main` plus its `vX.Y.Z` tag, which builds the release with the binaries.
