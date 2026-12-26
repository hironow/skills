//go:build unix

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// ghWorld is a repository with a lock, on a machine whose only programs are those in bin.
type ghWorld struct {
	t                    *testing.T
	repo, bin, githubEnv string
	curlCalls            string
}

func newGHWorld(t *testing.T, served []byte, digest string) *ghWorld {
	t.Helper()
	dir := t.TempDir()
	w := &ghWorld{t: t, repo: filepath.Join(dir, "repo"), bin: filepath.Join(dir, "bin"), githubEnv: filepath.Join(dir, "path"), curlCalls: filepath.Join(dir, "curl.txt")}
	pins := core.ReleaseExternal()
	pins.GHVersion, pins.GHSHA256LinuxAMD64, pins.GHSHA256LinuxARM64 = "1.2.3", digest, digest
	release := upgradeRelease("1.0.0")
	writeFile(t, filepath.Join(w.repo, filepath.FromSlash(core.LockPath)), core.FormatLock(core.Lock{Release: release, External: pins}), 0o644)
	runGitOut(t, w.repo, "init", "-q")
	for name, src := range map[string]string{"tbd": "templates/shim/tbd", "ensure-gh": "templates/shim/ensure-gh"} {
		script, err := readTemplate(src)
		if err != nil {
			t.Fatal(err)
		}
		writeExec(t, filepath.Join(w.repo, ".tbd", "bin", name), string(script))
	}
	for _, name := range []string{"bash", "env", "git", "dirname", "cat"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(os.MkdirAll(w.bin, 0o755), os.Symlink(path, filepath.Join(w.bin, name))); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(dir, "served")
	writeFile(t, archive, string(served), 0o644)
	writeExec(t, filepath.Join(w.bin, "curl"), fmt.Sprintf("#!/usr/bin/env bash\necho \"$*\" >> %q\nwhile [ \"$1\" != -o ]; do shift; done\ncat %q > \"$2\"\n", w.curlCalls, archive))
	return w
}

func (w *ghWorld) ensure() (int, string) {
	w.t.Helper()
	exe, err := os.Executable()
	if err != nil {
		w.t.Fatal(err)
	}
	cmd := exec.Command("/bin/bash", filepath.Join(w.repo, ".tbd", "bin", "ensure-gh"))
	cmd.Dir = w.repo
	cmd.Env = []string{"PATH=" + w.bin, "HOME=" + w.repo, "RUNNER_TEMP=" + w.t.TempDir(), "GITHUB_PATH=" + w.githubEnv, "TBD_BIN=" + exe, actAsTBD + "=1"}
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		w.t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), string(out)
}

func (w *ghWorld) read(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

func fakeGHArchive(t *testing.T, program string) []byte {
	t.Helper()
	var raw bytes.Buffer
	zipped := gzip.NewWriter(&raw)
	files := tar.NewWriter(zipped)
	header := tar.Header{Name: "gh_1.2.3_linux_" + runtime.GOARCH + "/bin/gh", Mode: 0o755, Size: int64(len(program))}
	if err := files.WriteHeader(&header); err != nil {
		t.Fatal(err)
	}
	_, err := files.Write([]byte(program))
	if err := errors.Join(err, files.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	return raw.Bytes()
}

func TestEnsureGHKeepsTheGHThatIsThere(t *testing.T) {
	w := newGHWorld(t, []byte("not needed"), strings.Repeat("a", 64))
	writeExec(t, filepath.Join(w.bin, "gh"), "#!/usr/bin/env bash\necho \"gh version 9.9.9 (today)\"\necho more\n")
	if code, out := w.ensure(); code != 0 || out != "gh version 9.9.9 (today)\n" {
		t.Errorf("exit %d, %s", code, out)
	}
	if w.read(w.curlCalls) != "" || w.read(w.githubEnv) != "" {
		t.Errorf("downloaded %q, changed the path to %q", w.read(w.curlCalls), w.read(w.githubEnv))
	}
}

// tbd cannot run a gh that only a relative folder of the path has, but it is there: the person has to mend the path.
func TestEnsureGHDownloadsNoneNextToAGHInARelativeFolder(t *testing.T) {
	w := newGHWorld(t, []byte("not needed"), strings.Repeat("a", 64))
	writeExec(t, filepath.Join(w.repo, "tools", "gh"), "#!/usr/bin/env bash\necho here\n")
	w.bin = "tools:" + w.bin
	if code, out := w.ensure(); code != 2 || !strings.Contains(out, "relative to current directory") || w.read(w.curlCalls) != "" {
		t.Errorf("exit %d, downloaded %q, %s", code, w.read(w.curlCalls), out)
	}
}

func TestEnsureGHInstallsWhatTheLockPins(t *testing.T) {
	archive := fakeGHArchive(t, "#!/usr/bin/env bash\necho \"gh version 1.2.3 (then)\"\n")
	w := newGHWorld(t, archive, core.SHA256Hex(archive))
	code, out := w.ensure()
	if runtime.GOOS != "linux" {
		if code != 2 || !strings.Contains(out, runtime.GOOS) || w.read(w.curlCalls) != "" {
			t.Errorf("the lock pins gh for Linux only: exit %d, %s", code, out)
		}
		return
	}
	if code != 0 || out != "gh version 1.2.3 (then)\n" {
		t.Errorf("exit %d, %s", code, out)
	}
	if calls := w.read(w.curlCalls); strings.Count(calls, "\n") != 1 || !strings.Contains(calls, "/v1.2.3/gh_1.2.3_linux_"+runtime.GOARCH+".tar.gz") {
		t.Errorf("curl ran with %q", calls)
	}
	found, err := exec.Command("/bin/bash", filepath.Join(strings.TrimSpace(w.read(w.githubEnv)), "gh")).Output()
	if err != nil || !strings.Contains(string(found), "1.2.3") {
		t.Errorf("the next steps get %q, %v", found, err)
	}
}

func TestEnsureGHRefusesWhatTheLockDoesNotPin(t *testing.T) {
	w := newGHWorld(t, fakeGHArchive(t, "#!/usr/bin/env bash\necho bad\n"), strings.Repeat("a", 64))
	if code, out := w.ensure(); code != 2 || strings.Contains(out, "bad") || w.read(w.githubEnv) != "" {
		t.Errorf("exit %d, path %q, %s", code, w.read(w.githubEnv), out)
	}
}

func TestEnsureGHKeepsAFailedInstallOffThePath(t *testing.T) {
	archive := fakeGHArchive(t, "#!/usr/bin/env bash\necho new\n")
	w := newGHWorld(t, archive, core.SHA256Hex(archive))
	curl := filepath.Join(w.bin, "curl")
	mkdir, err := exec.LookPath("mkdir")
	if err != nil {
		t.Fatal(err)
	}
	writeExec(t, curl, w.read(curl)+fmt.Sprintf("%q \"${2%%/*}/gh\" # gh cannot be written\n", mkdir))
	if code, out := w.ensure(); code != 2 || w.read(w.githubEnv) != "" {
		t.Errorf("exit %d, path %q, %s", code, w.read(w.githubEnv), out)
	}
}

func TestAFailedDownloadOfGHIsRepeated(t *testing.T) {
	served := filepath.Join(t.TempDir(), "served")
	writeFile(t, served, "gh", 0o644)
	for failures, want := range map[int]string{0: "gh", 3: "gh", 4: "Could not resolve host"} {
		dir := t.TempDir()
		writeFailingCurl(t, dir, failures, served)
		t.Setenv("PATH", pathWith(dir))
		file := filepath.Join(dir, "gh.tar.gz")
		err := download(t.Context(), "https://example.invalid/gh.tar.gz", file, time.Millisecond)
		got, _ := os.ReadFile(file)
		if err != nil {
			got = []byte(err.Error())
		}
		if (err == nil) != (failures < 4) || !strings.Contains(string(got), want) {
			t.Errorf("after %d failures: %s, want %q", failures, got, want)
		}
	}
}

func TestEnsureGHNeedsGHInTheArchive(t *testing.T) {
	good := fakeGHArchive(t, "#!/usr/bin/env bash\n")
	for name, archive := range map[string][]byte{"a web page": []byte("<html>"), "half an archive": good[:len(good)/2]} {
		if got, err := fileInTarGz(archive, "gh_1.2.3_linux_"+runtime.GOARCH+"/bin/gh"); err == nil {
			t.Errorf("%s: got %q", name, got)
		}
	}
	if got, err := fileInTarGz(good, "bin/gh"); err == nil {
		t.Errorf("an archive without gh: got %q", got)
	}
}
