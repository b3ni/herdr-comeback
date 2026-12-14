package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// installEnv is the machine scripts/install.sh runs on, with no network: fake curl, wget and go, and a fake uname.
type installEnv struct {
	OS, Arch string   // what uname -s and uname -m answer
	Offline  bool     // curl and wget fail as they do without network
	Without  []string // tools left out of PATH: "curl", "wget", "go"
	GoFails  bool     // go build writes half a binary and fails
}

type installResult struct {
	plugin string // the plugin folder, with herdr-plugin.toml at version 1.2.3
	tmpdir string // the TMPDIR the script gets
	calls  string // one line per curl, wget or go call
	stderr string
	err    error
}

// The real tools install.sh (and the fakes) use; the rest of PATH is only the fakes.
var installTools = []string{"sh", "dirname", "mktemp", "rm", "awk", "sha256sum", "tar", "gzip", "mkdir", "mv", "chmod", "cp", "cat", "sed"}

// fakeRelease leaves in dir what GitHub would serve under releases/download/: the v1.2.3 release with the archive of
// each platform, whose comeback says which one it is, and its checksums.txt.
func fakeRelease(t *testing.T, dir string, platforms ...string) {
	t.Helper()
	rel := filepath.Join(dir, "v1.2.3")
	if err := os.MkdirAll(rel, 0o755); err != nil {
		t.Fatal(err)
	}
	var sums strings.Builder
	for _, p := range platforms {
		name := "comeback-" + p + ".tar.gz"
		data := tarGz(t, "comeback", "binary "+p)
		if err := os.WriteFile(filepath.Join(rel, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), name)
	}
	if err := os.WriteFile(filepath.Join(rel, "checksums.txt"), []byte(sums.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func tarGz(t *testing.T, name, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// runInstall runs scripts/install.sh, from another folder, in a copy of the plugin, with the releases of the
// releases folder (as fakeRelease leaves them) behind the fake curl and wget.
func runInstall(t *testing.T, env installEnv, releases string) installResult {
	t.Helper()
	dir := t.TempDir()
	r := installResult{plugin: filepath.Join(dir, "plugin"), tmpdir: filepath.Join(dir, "tmp")}
	script, err := os.ReadFile(filepath.Join("scripts", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	manifest := "id = \"herdr-comeback\"\nversion = \"1.2.3\"\nmin_herdr_version = \"0.9.5\"\n"
	for path, data := range map[string]string{"scripts/install.sh": string(script), "herdr-plugin.toml": manifest} {
		path = filepath.Join(r.plugin, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{r.tmpdir, filepath.Join(dir, "elsewhere"), filepath.Join(dir, "bin")} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	bin := filepath.Join(dir, "bin")
	for _, tool := range installTools {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatalf("install.sh needs %s: %v", tool, err)
		}
		if err := os.Symlink(path, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	calls := filepath.Join(dir, "calls.log")
	// fetch: the end of a fake curl or wget, with the URL in $url and the file to write in $out.
	fetch := `f='` + releases + `'/${url#https://github.com/b3ni/herdr-comeback/releases/download/}
[ -f "$f" ] || exit 22
cp "$f" "$out"
`
	if env.Offline {
		fetch = "exit 6\n"
	}
	fakes := map[string]string{
		"uname": "case $1 in -s) echo " + env.OS + " ;; -m) echo " + env.Arch + " ;; esac\n",
		"curl": `echo "curl $*" >> '` + calls + `'
while [ $# -gt 1 ]; do [ "$1" = -o ] && out=$2; shift; done
url=$1
` + fetch,
		"wget": `echo "wget $*" >> '` + calls + `'
while [ $# -gt 1 ]; do [ "$1" = -O ] && out=$2; shift; done
url=$1
` + fetch,
		"go": `echo "go $*" >> '` + calls + `'
[ -f herdr-plugin.toml ] || { echo "go: not in the plugin folder" >&2; exit 1; }
while [ $# -gt 1 ]; do [ "$1" = -o ] && out=$2; shift; done
printf 'built by go' > "$out" && chmod +x "$out"
`,
	}
	if env.GoFails {
		fakes["go"] += "echo 'go: build failed' >&2\nexit 1\n"
	}
	for name, body := range fakes {
		if contains(env.Without, name) {
			continue
		}
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cmd := exec.Command(filepath.Join(bin, "sh"), filepath.Join(r.plugin, "scripts", "install.sh"))
	cmd.Dir = filepath.Join(dir, "elsewhere")
	cmd.Env = []string{"PATH=" + bin, "TMPDIR=" + r.tmpdir}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	r.err = cmd.Run()
	r.stderr = stderr.String()
	log, _ := os.ReadFile(calls)
	r.calls = string(log)
	return r
}

// called says whether calls has a call of tool with an argument that contains arg.
func called(calls, tool, arg string) bool {
	for _, line := range strings.Split(calls, "\n") {
		if strings.HasPrefix(line, tool+" ") && strings.Contains(line, arg) {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// binComeback returns what bin/comeback holds, failing if it is not there or not executable.
func (r installResult) binComeback(t *testing.T) string {
	t.Helper()
	path := filepath.Join(r.plugin, "bin", "comeback")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("bin/comeback: %v (stderr: %s)", err, r.stderr)
	}
	if info.Mode()&0o111 == 0 {
		t.Errorf("bin/comeback is not executable: %v", info.Mode())
	}
	data, _ := os.ReadFile(path)
	return string(data)
}

func TestInstallDownloadsTheReleaseBinary(t *testing.T) {
	releases := t.TempDir()
	fakeRelease(t, releases, "linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64")
	url := "https://github.com/b3ni/herdr-comeback/releases/download/v1.2.3/"
	for _, c := range []struct {
		env      installEnv
		platform string
		tool     string
	}{
		{installEnv{OS: "Linux", Arch: "x86_64"}, "linux-amd64", "curl"},
		{installEnv{OS: "Linux", Arch: "aarch64"}, "linux-arm64", "curl"},
		{installEnv{OS: "Darwin", Arch: "x86_64"}, "darwin-amd64", "curl"},
		{installEnv{OS: "Darwin", Arch: "arm64"}, "darwin-arm64", "curl"},
		{installEnv{OS: "Linux", Arch: "x86_64", Without: []string{"curl"}}, "linux-amd64", "wget"},
	} {
		t.Run(c.platform+" with "+c.tool, func(t *testing.T) {
			r := runInstall(t, c.env, releases)
			if r.err != nil {
				t.Fatalf("install.sh: %v\n%s", r.err, r.stderr)
			}
			if got := r.binComeback(t); got != "binary "+c.platform {
				t.Errorf("bin/comeback = %q, want the one of %s", got, c.platform)
			}
			for _, file := range []string{"comeback-" + c.platform + ".tar.gz", "checksums.txt"} {
				if !called(r.calls, c.tool, url+file) {
					t.Errorf("want %s of %s, calls:\n%s", c.tool, url+file, r.calls)
				}
			}
			if strings.Contains(r.calls, "go ") {
				t.Errorf("want no go call, calls:\n%s", r.calls)
			}
			if left, _ := os.ReadDir(r.tmpdir); len(left) > 0 {
				t.Errorf("install.sh left %d temporary files", len(left))
			}
		})
	}
}

// The manifest herdr reads builds with install.sh and launches what it leaves.
func TestManifestInstallsAndLaunchesBinComeback(t *testing.T) {
	f, err := os.Open("herdr-plugin.toml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	commands := map[string][]string{} // section ([[build]], [[startup]], [[actions]]) -> its commands
	section := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[[") {
			section = line
		}
		if cmd, ok := strings.CutPrefix(line, "command = "); ok {
			commands[section] = append(commands[section], cmd)
		}
	}
	if got := commands["[[build]]"]; len(got) != 1 || got[0] != `["sh", "scripts/install.sh"]` {
		t.Errorf("[[build]] commands = %v, want only sh scripts/install.sh", got)
	}
	for _, s := range []string{"[[startup]]", "[[actions]]"} {
		if len(commands[s]) == 0 {
			t.Errorf("no %s command", s)
		}
		for _, cmd := range commands[s] {
			if !strings.HasPrefix(cmd, `["./bin/comeback"`) {
				t.Errorf("%s command = %s, want ./bin/comeback", s, cmd)
			}
		}
	}
}

func TestInstallBuildsWithGoWhenTheReleaseFails(t *testing.T) {
	good := t.TempDir()
	fakeRelease(t, good, "linux-amd64")
	tampered := t.TempDir() // its archive is not the one its checksums.txt says
	fakeRelease(t, tampered, "linux-amd64")
	if err := os.WriteFile(filepath.Join(tampered, "v1.2.3", "comeback-linux-amd64.tar.gz"), tarGz(t, "comeback", "evil"), 0o644); err != nil {
		t.Fatal(err)
	}
	linux := installEnv{OS: "Linux", Arch: "x86_64"}
	for _, c := range []struct {
		name     string
		env      installEnv
		releases string
		reason   string // what the error says failed
	}{
		{"no release of the version", linux, t.TempDir(), "could not download comeback-linux-amd64.tar.gz"},
		{"no network", installEnv{OS: "Linux", Arch: "x86_64", Offline: true}, good, "could not download comeback-linux-amd64.tar.gz"},
		{"checksum mismatch", linux, tampered, "SHA-256 of comeback-linux-amd64.tar.gz"},
		{"platform without binary", installEnv{OS: "Linux", Arch: "riscv64"}, good, "no comeback binary for Linux riscv64"},
		{"neither curl nor wget", installEnv{OS: "Linux", Arch: "x86_64", Without: []string{"curl", "wget"}}, good, "neither curl nor wget"},
	} {
		t.Run(c.name+" with go", func(t *testing.T) {
			r := runInstall(t, c.env, c.releases)
			if r.err != nil {
				t.Fatalf("install.sh: %v\n%s", r.err, r.stderr)
			}
			if got := r.binComeback(t); got != "built by go" {
				t.Errorf("bin/comeback = %q, want the one go builds", got)
			}
			if !called(r.calls, "go", "build -o ") {
				t.Errorf("want go build -o, calls:\n%s", r.calls)
			}
			if !strings.Contains(r.stderr, c.reason) {
				t.Errorf("stderr = %q, want it to say %q", r.stderr, c.reason)
			}
			if left, _ := os.ReadDir(r.tmpdir); len(left) > 0 {
				t.Errorf("install.sh left %d temporary files", len(left))
			}
		})
		t.Run(c.name+" without go", func(t *testing.T) {
			env := c.env
			env.Without = append(append([]string{}, env.Without...), "go")
			r := runInstall(t, env, c.releases)
			if r.err == nil {
				t.Fatal("want install.sh to fail")
			}
			if !strings.Contains(r.stderr, c.reason) || !strings.Contains(r.stderr, "Go") {
				t.Errorf("stderr = %q, want it to say %q and that it needs Go", r.stderr, c.reason)
			}
			if _, err := os.Stat(filepath.Join(r.plugin, "bin")); !os.IsNotExist(err) {
				t.Errorf("want no bin folder, stat: %v", err)
			}
			if left, _ := os.ReadDir(r.tmpdir); len(left) > 0 {
				t.Errorf("install.sh left %d temporary files", len(left))
			}
		})
	}
}

func TestInstallFailsWhenGoBuildFails(t *testing.T) {
	r := runInstall(t, installEnv{OS: "Linux", Arch: "x86_64", Offline: true, GoFails: true}, t.TempDir())
	if r.err == nil {
		t.Fatal("want install.sh to fail")
	}
	if !strings.Contains(r.stderr, "go build failed") {
		t.Errorf("stderr = %q, want it to say go build failed", r.stderr)
	}
	if _, err := os.Stat(filepath.Join(r.plugin, "bin")); !os.IsNotExist(err) {
		t.Errorf("want no bin folder, stat: %v", err)
	}
	if left, _ := os.ReadDir(r.tmpdir); len(left) > 0 {
		t.Errorf("install.sh left %d temporary files", len(left))
	}
}

// An archive that checksums.txt does not list is not trusted: it builds with Go, as with a checksum that does not
// match.
func TestInstallRejectsAnArchiveMissingFromChecksums(t *testing.T) {
	releases := t.TempDir()
	fakeRelease(t, releases, "linux-amd64", "darwin-arm64")
	sums := filepath.Join(releases, "v1.2.3", "checksums.txt")
	data, err := os.ReadFile(sums)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, line := range strings.SplitAfter(string(data), "\n") {
		if !strings.Contains(line, "comeback-linux-amd64.tar.gz") {
			kept = append(kept, line)
		}
	}
	if err := os.WriteFile(sums, []byte(strings.Join(kept, "")), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runInstall(t, installEnv{OS: "Linux", Arch: "x86_64"}, releases)
	if r.err != nil {
		t.Fatalf("install.sh: %v\n%s", r.err, r.stderr)
	}
	if got := r.binComeback(t); got != "built by go" {
		t.Errorf("bin/comeback = %q, want the one go builds", got)
	}
	if !strings.Contains(r.stderr, "SHA-256 of comeback-linux-amd64.tar.gz") {
		t.Errorf("stderr = %q, want it to say the SHA-256 does not match", r.stderr)
	}
}

// bin/comeback is what [[startup]] and [[actions]] launch, so it is executable even if the archive does not say so.
func TestInstallLeavesAnExecutableBinComeback(t *testing.T) {
	releases := t.TempDir()
	rel := filepath.Join(releases, "v1.2.3")
	if err := os.MkdirAll(rel, 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	content := "binary linux-amd64"
	if err := tw.WriteHeader(&tar.Header{Name: "comeback", Mode: 0o644, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	name := "comeback-linux-amd64.tar.gz"
	if err := os.WriteFile(filepath.Join(rel, name), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	sums := fmt.Sprintf("%x  %s\n", sha256.Sum256(buf.Bytes()), name)
	if err := os.WriteFile(filepath.Join(rel, "checksums.txt"), []byte(sums), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runInstall(t, installEnv{OS: "Linux", Arch: "x86_64"}, releases)
	if r.err != nil {
		t.Fatalf("install.sh: %v\n%s", r.err, r.stderr)
	}
	if got := r.binComeback(t); got != content { // binComeback also fails if it is not executable
		t.Errorf("bin/comeback = %q, want the one of the archive", got)
	}
}

// Without -f (--fail), the real curl exits 0 on a 404 and leaves the error page as the file, so a missing release
// would read as a checksum mismatch instead of "could not download".
func TestInstallCurlFailsOnHTTPErrors(t *testing.T) {
	releases := t.TempDir()
	fakeRelease(t, releases, "linux-amd64")
	r := runInstall(t, installEnv{OS: "Linux", Arch: "x86_64"}, releases)
	if r.err != nil {
		t.Fatalf("install.sh: %v\n%s", r.err, r.stderr)
	}
	n := 0
	for _, line := range strings.Split(r.calls, "\n") {
		args := strings.Fields(line)
		if len(args) == 0 || args[0] != "curl" {
			continue
		}
		n++
		fail := false
		for _, a := range args[1:] {
			if a == "--fail" || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "f")) {
				fail = true
			}
		}
		if !fail {
			t.Errorf("curl call without -f: %s", line)
		}
	}
	if n == 0 {
		t.Errorf("want curl calls, calls:\n%s", r.calls)
	}
}
