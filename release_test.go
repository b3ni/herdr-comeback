package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

const sampleChangelog = `# Changelog

## 1.2.3

- Installs without Go.

## 1.2.2

- Older.
`

// runRelease runs scripts/release.sh VERSION dist, from another folder, in a copy of the module with sampleChangelog.
// It returns the dist folder.
func runRelease(t *testing.T, version string) (string, string, error) {
	t.Helper()
	dir := t.TempDir()
	module := filepath.Join(dir, "module")
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, "go.mod", filepath.Join("scripts", "release.sh"))
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(module, filepath.Dir(f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(module, f), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(module, "CHANGELOG.md"), []byte(sampleChangelog), 0o644); err != nil {
		t.Fatal(err)
	}
	dist := filepath.Join(dir, "dist")
	cmd := exec.Command("sh", filepath.Join(module, "scripts", "release.sh"), version, dist)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err = cmd.Run()
	return dist, stderr.String(), err
}

// untar returns the files of a .tar.gz, by name.
func untar(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		files[h.Name], _ = io.ReadAll(tr)
	}
}

func TestReleaseBuildsWhatInstallDownloads(t *testing.T) {
	if testing.Short() {
		t.Skip("builds comeback for four platforms")
	}
	dist, stderr, err := runRelease(t, "1.2.3")
	if err != nil {
		t.Fatalf("release.sh: %v\n%s", err, stderr)
	}

	notes, _ := os.ReadFile(filepath.Join(dist, "notes.md"))
	if got := strings.TrimSpace(string(notes)); got != "- Installs without Go." {
		t.Errorf("notes.md = %q, want the 1.2.3 section of CHANGELOG.md", got)
	}

	var sums []string
	for _, c := range []struct {
		platform string
		check    func(io.ReaderAt) error
	}{
		{"linux-amd64", isELF(elf.EM_X86_64)},
		{"linux-arm64", isELF(elf.EM_AARCH64)},
		{"darwin-amd64", isMachO(macho.CpuAmd64)},
		{"darwin-arm64", isMachO(macho.CpuArm64)},
	} {
		name := "comeback-" + c.platform + ".tar.gz"
		data, err := os.ReadFile(filepath.Join(dist, name))
		if err != nil {
			t.Error(err)
			continue
		}
		sums = append(sums, fmt.Sprintf("%x  %s", sha256.Sum256(data), name))
		files := untar(t, data)
		if len(files) != 1 || files["comeback"] == nil {
			t.Errorf("%s holds %d files, want only comeback", name, len(files))
			continue
		}
		if err := c.check(bytes.NewReader(files["comeback"])); err != nil {
			t.Errorf("comeback of %s: %v", name, err)
		}
	}
	got, _ := os.ReadFile(filepath.Join(dist, "checksums.txt"))
	lines := strings.Split(strings.TrimSpace(string(got)), "\n")
	sort.Strings(lines)
	sort.Strings(sums)
	if !reflect.DeepEqual(lines, sums) {
		t.Errorf("checksums.txt =\n%s\nwant, in any order:\n%s", got, strings.Join(sums, "\n"))
	}

	// install.sh, with dist as the v1.2.3 release, installs the binary of the platform.
	releases := t.TempDir()
	if err := os.Rename(dist, filepath.Join(releases, "v1.2.3")); err != nil {
		t.Fatal(err)
	}
	r := runInstall(t, installEnv{OS: "Linux", Arch: "x86_64"}, releases)
	if r.err != nil {
		t.Fatalf("install.sh: %v\n%s", r.err, r.stderr)
	}
	archive, _ := os.ReadFile(filepath.Join(releases, "v1.2.3", "comeback-linux-amd64.tar.gz"))
	if r.binComeback(t) != string(untar(t, archive)["comeback"]) {
		t.Error("bin/comeback is not the comeback of comeback-linux-amd64.tar.gz")
	}
}

func isELF(machine elf.Machine) func(io.ReaderAt) error {
	return func(r io.ReaderAt) error {
		f, err := elf.NewFile(r)
		if err != nil {
			return err
		}
		if f.Machine != machine {
			return fmt.Errorf("machine %v, want %v", f.Machine, machine)
		}
		if f.Section(".interp") != nil {
			return fmt.Errorf("dynamically linked, want it built without cgo")
		}
		return nil
	}
}

func isMachO(cpu macho.Cpu) func(io.ReaderAt) error {
	return func(r io.ReaderAt) error {
		f, err := macho.NewFile(r)
		if err != nil {
			return err
		}
		if f.Cpu != cpu {
			return fmt.Errorf("cpu %v, want %v", f.Cpu, cpu)
		}
		return nil
	}
}

func TestReleaseFailsWithoutItsChangelogSection(t *testing.T) {
	dist, stderr, err := runRelease(t, "1.2.4")
	if err == nil {
		t.Fatal("want release.sh to fail")
	}
	if !strings.Contains(stderr, "## 1.2.4") {
		t.Errorf("stderr = %q, want it to say CHANGELOG.md has no ## 1.2.4", stderr)
	}
	if left, _ := filepath.Glob(filepath.Join(dist, "*.tar.gz")); len(left) > 0 {
		t.Errorf("want nothing built, got %v", left)
	}
}
