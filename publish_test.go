package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitIn runs git in dir, with no user or system configuration, and returns its output without the final newline.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := gitRun(dir, args...)
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func gitRun(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=Ada Dev", "GIT_AUTHOR_EMAIL=ada@example.com",
		"GIT_COMMITTER_NAME=Gitea", "GIT_COMMITTER_EMAIL=gitea@example.com")
	out, err := cmd.CombinedOutput()
	return strings.TrimRight(string(out), "\n"), err
}

// giteaRepo is the repository on Gitea: the plugin plus what only its author's setup needs.
var giteaFiles = map[string]string{
	"README.md":                           "# readme\n",
	"herdr-plugin.toml":                   "version = \"0.0.0\"\n",
	"scripts/install.sh":                  "echo install\n",
	".github/workflows/release.yml":       "name: Release\n",
	".gitea/workflows/ci.yml":             "name: CI\n",
	".gitea/workflows/publish-github.yml": "name: Publish\n",
	".claude/settings.json":               "{}\n",
	".omni/proyecto.md":                   "ficha\n",
	"CLAUDE.md":                           "# claude\n",
}

// The files GitHub gets: everything but .claude/, .omni/, CLAUDE.md and .gitea/.
var githubFiles = []string{".github/workflows/release.yml", "README.md", "herdr-plugin.toml", "scripts/install.sh"}

// newGitea creates the Gitea repository with giteaFiles committed.
func newGitea(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	for name, content := range giteaFiles {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "feat: first")
	return dir
}

// release commits a change and tags it, as merging a release PR does on Gitea.
func release(t *testing.T, gitea, tag string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(gitea, "herdr-plugin.toml"), []byte("version = \""+strings.TrimPrefix(tag, "v")+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, gitea, "commit", "-q", "-a", "-m", "Merge pull request 'release "+tag+"'")
	gitIn(t, gitea, "tag", tag)
}

// newGithub creates the empty GitHub repository: a bare one, which a plain path works as the remote of.
func newGithub(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "--bare", "-b", "main")
	return dir
}

// publish runs scripts/publish-github.sh TAG in the Gitea repository, with github as the remote.
func publish(t *testing.T, gitea, github, tag string, extraEnv ...string) (string, error) {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("scripts", "publish-github.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", script, tag)
	cmd.Dir = gitea
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GITHUB_REMOTE="+github)
	cmd.Env = append(cmd.Env, extraEnv...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	return out.String(), err
}

func TestPublishGithubFirstVersionIsOneCommitWithoutTheAuthorsSetup(t *testing.T) {
	gitea, github := newGitea(t), newGithub(t)
	release(t, gitea, "v0.1.0")

	if out, err := publish(t, gitea, github, "v0.1.0"); err != nil {
		t.Fatalf("publish-github.sh: %v\n%s", err, out)
	}

	if got := gitIn(t, github, "rev-list", "--count", "main"); got != "1" {
		t.Errorf("main has %s commits, want 1", got)
	}
	if got := gitIn(t, github, "log", "-1", "--format=%s", "main"); got != "Release v0.1.0" {
		t.Errorf("commit subject = %q, want %q", got, "Release v0.1.0")
	}
	if got := gitIn(t, github, "ls-tree", "-r", "--name-only", "main"); got != strings.Join(githubFiles, "\n") {
		t.Errorf("main has the files\n%s\nwant\n%s", got, strings.Join(githubFiles, "\n"))
	}
	if got := gitIn(t, github, "show", "main:herdr-plugin.toml"); got != `version = "0.1.0"` {
		t.Errorf("herdr-plugin.toml in main = %q, want the one of the tag", got)
	}
	if tag, head := gitIn(t, github, "rev-parse", "v0.1.0^{commit}"), gitIn(t, github, "rev-parse", "main"); tag != head {
		t.Errorf("tag v0.1.0 is %s, main is %s: the tag must point to the commit of the version", tag, head)
	}
	if got := gitIn(t, github, "log", "-1", "--format=%an <%ae>", "main"); got != "Ada Dev <ada@example.com>" {
		t.Errorf("author = %q, want the one of the tagged commit", got)
	}
}

func TestPublishGithubWorkflowRunsTheScriptsOnMainAndOnEveryVersionTag(t *testing.T) {
	workflow := readFile(t, filepath.Join(".gitea", "workflows", "publish-github.yml"))
	for _, want := range []string{
		"branches: [main]", // the merge of a release PR
		`tags: ["v*"]`,     // every vX.Y.Z tag
		"contents: write",  // to push the tag
		"sh scripts/tag-version.sh",
		"sh scripts/publish-github.sh",
		"GH_PUBLISH_TOKEN: ${{ secrets.GH_PUBLISH_TOKEN }}", // the secret the author stores
		"actions/checkout",
	} {
		if !strings.Contains(workflow, want) {
			t.Errorf("publish-github.yml does not contain %q", want)
		}
	}
	if strings.Contains(workflow, "pull_request") {
		t.Error("publish-github.yml must only run on main and on tags")
	}
}

func TestPublishGithubNextVersionGoesOnTopOfTheLast(t *testing.T) {
	gitea, github := newGitea(t), newGithub(t)
	release(t, gitea, "v0.1.0")
	if out, err := publish(t, gitea, github, "v0.1.0"); err != nil {
		t.Fatalf("v0.1.0: %v\n%s", err, out)
	}
	first := gitIn(t, github, "rev-parse", "main")
	release(t, gitea, "v0.2.0")

	if out, err := publish(t, gitea, github, "v0.2.0"); err != nil {
		t.Fatalf("v0.2.0: %v\n%s", err, out)
	}

	if got := gitIn(t, github, "rev-list", "--count", "main"); got != "2" {
		t.Errorf("main has %s commits, want one per version (2)", got)
	}
	if got := gitIn(t, github, "rev-parse", "main^"); got != first {
		t.Errorf("parent of main = %s, want the commit of v0.1.0 (%s)", got, first)
	}
	if got := gitIn(t, github, "log", "-1", "--format=%s", "main"); got != "Release v0.2.0" {
		t.Errorf("commit subject = %q, want %q", got, "Release v0.2.0")
	}
	if got := gitIn(t, github, "rev-parse", "v0.2.0^{commit}"); got != gitIn(t, github, "rev-parse", "main") {
		t.Errorf("tag v0.2.0 does not point to main")
	}
	if got := gitIn(t, github, "rev-parse", "v0.1.0^{commit}"); got != first {
		t.Errorf("tag v0.1.0 moved to %s, want %s", got, first)
	}
}

func TestPublishGithubDoesNothingIfGithubHasTheTag(t *testing.T) {
	gitea, github := newGitea(t), newGithub(t)
	release(t, gitea, "v0.1.0")
	if out, err := publish(t, gitea, github, "v0.1.0"); err != nil {
		t.Fatalf("first run: %v\n%s", err, out)
	}
	before := gitIn(t, github, "for-each-ref")

	out, err := publish(t, gitea, github, "v0.1.0")

	if err != nil {
		t.Fatalf("second run: %v\n%s", err, out)
	}
	if after := gitIn(t, github, "for-each-ref"); after != before {
		t.Errorf("a repeated run changed GitHub:\n%s\nwas\n%s", after, before)
	}
	if !strings.Contains(out, "already") {
		t.Errorf("the output does not say the tag is already there:\n%s", out)
	}
}

func TestPublishGithubFailsWithoutLeavingATagWithoutItsCommit(t *testing.T) {
	gitea, github := newGitea(t), newGithub(t)
	release(t, gitea, "v0.1.0")
	// GitHub refuses to update main, as a protected branch would.
	hook := filepath.Join(github, "hooks", "update")
	script := "#!/bin/sh\n[ \"$1\" = refs/heads/main ] && exit 1\nexit 0\n"
	if err := os.WriteFile(hook, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	out, err := publish(t, gitea, github, "v0.1.0")

	if err == nil {
		t.Fatalf("publish-github.sh succeeded although GitHub rejected main:\n%s", out)
	}
	if refs := gitIn(t, github, "for-each-ref"); refs != "" {
		t.Errorf("GitHub kept refs after the failure:\n%s", refs)
	}
}

func TestPublishGithubFailsIfGithubIsNotReachable(t *testing.T) {
	gitea := newGitea(t)
	release(t, gitea, "v0.1.0")

	out, err := publish(t, gitea, filepath.Join(t.TempDir(), "missing.git"), "v0.1.0")

	if err == nil {
		t.Fatalf("publish-github.sh succeeded without a remote:\n%s", out)
	}
}

func TestPublishGithubNeedsAVersionTagThatExists(t *testing.T) {
	gitea, github := newGitea(t), newGithub(t)
	release(t, gitea, "v0.1.0")

	for _, tag := range []string{"v9.9.9", "main", ""} {
		if out, err := publish(t, gitea, github, tag); err == nil {
			t.Errorf("publish-github.sh %q succeeded:\n%s", tag, out)
		}
	}
	if refs := gitIn(t, github, "for-each-ref"); refs != "" {
		t.Errorf("GitHub got refs from invalid tags:\n%s", refs)
	}
}

func TestPublishGithubKeepsTheTokenOutOfItsOutput(t *testing.T) {
	gitea, github := newGitea(t), newGithub(t)
	release(t, gitea, "v0.1.0")

	out, err := publish(t, gitea, github, "v0.1.0", "GH_PUBLISH_TOKEN=s3cret-token")

	if err != nil {
		t.Fatalf("publish-github.sh: %v\n%s", err, out)
	}
	if strings.Contains(out, "s3cret-token") {
		t.Errorf("the output has the token:\n%s", out)
	}
}

func TestPublishGithubWorksWhenTheTagHasNoneOfTheExcludedPaths(t *testing.T) {
	gitea, github := newGitea(t), newGithub(t)
	gitIn(t, gitea, "rm", "-r", "-q", ".claude", ".omni", ".gitea", "CLAUDE.md")
	release(t, gitea, "v0.1.0")

	if out, err := publish(t, gitea, github, "v0.1.0"); err != nil {
		t.Fatalf("publish-github.sh: %v\n%s", err, out)
	}

	if got := gitIn(t, github, "ls-tree", "-r", "--name-only", "main"); got != strings.Join(githubFiles, "\n") {
		t.Errorf("main has the files\n%s\nwant\n%s", got, strings.Join(githubFiles, "\n"))
	}
}

// tagVersion runs scripts/tag-version.sh in a clone of the Gitea repository made as actions/checkout does: only the
// last commit of main, without tags. It returns the clone and what the script prints on its standard output.
func tagVersion(t *testing.T, gitea string) (clone, tag string, err error) {
	t.Helper()
	clone = filepath.Join(t.TempDir(), "clone")
	gitIn(t, gitea, "clone", "-q", "--depth=1", "--no-tags", "file://"+gitea, clone)
	script, err := filepath.Abs(filepath.Join("scripts", "tag-version.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", script)
	cmd.Dir = clone
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.Output()
	return clone, string(out), err
}

func TestTagVersionTagsANewVersionAndItCanBePublished(t *testing.T) {
	gitea, github := newGitea(t), newGithub(t)
	release(t, gitea, "v0.1.0")
	gitIn(t, gitea, "tag", "-d", "v0.1.0") // merging the PR does not tag

	clone, tag, err := tagVersion(t, gitea)

	if err != nil || tag != "v0.1.0\n" {
		t.Fatalf("tag-version.sh printed %q (%v), want v0.1.0", tag, err)
	}
	if got, want := gitIn(t, gitea, "rev-parse", "v0.1.0^{commit}"), gitIn(t, gitea, "rev-parse", "main"); got != want {
		t.Errorf("tag v0.1.0 on Gitea is %s, want the merge commit %s", got, want)
	}
	if out, err := publish(t, clone, github, "v0.1.0"); err != nil {
		t.Fatalf("publish-github.sh: %v\n%s", err, out)
	}
	if got := gitIn(t, github, "show", "v0.1.0:herdr-plugin.toml"); got != `version = "0.1.0"` {
		t.Errorf("herdr-plugin.toml on GitHub = %q, want the one of the version", got)
	}
}

func TestTagVersionDoesNotMoveTheTagOfAPublishedVersion(t *testing.T) {
	gitea := newGitea(t)
	release(t, gitea, "v0.1.0")
	released := gitIn(t, gitea, "rev-parse", "v0.1.0")
	gitIn(t, gitea, "commit", "-q", "--allow-empty", "-m", "feat: after the release")

	clone, tag, err := tagVersion(t, gitea)

	if err != nil || tag != "v0.1.0\n" {
		t.Fatalf("tag-version.sh printed %q (%v), want v0.1.0", tag, err)
	}
	if got := gitIn(t, gitea, "rev-parse", "v0.1.0"); got != released {
		t.Errorf("tag v0.1.0 on Gitea moved to %s, want %s", got, released)
	}
	// publish-github.sh needs it in the clone, to retry a publication that failed.
	if got := gitIn(t, clone, "rev-parse", "v0.1.0"); got != released {
		t.Errorf("tag v0.1.0 in the clone is %s, want %s", got, released)
	}
}

func TestTagVersionFailsWithoutAVersion(t *testing.T) {
	gitea := newGitea(t)
	if err := os.WriteFile(filepath.Join(gitea, "herdr-plugin.toml"), []byte("name = \"x\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, gitea, "commit", "-q", "-a", "-m", "no version")

	if _, tag, err := tagVersion(t, gitea); err == nil {
		t.Errorf("tag-version.sh succeeded without a version and printed %q", tag)
	}
	if tags := gitIn(t, gitea, "tag"); tags != "" {
		t.Errorf("Gitea got the tags %s", tags)
	}
}
