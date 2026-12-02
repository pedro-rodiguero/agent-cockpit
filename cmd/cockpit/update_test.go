package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeRelease serves a latest release, tag, holding one archive built from files, and SHA256SUMS.
type fakeRelease struct {
	tag     string
	archive string            // the asset name
	files   map[string]string // base name → content, in the archive's folder
	badSum  bool
}

func (f fakeRelease) serve(t *testing.T) *httptest.Server {
	t.Helper()
	data := buildArchive(t, f.archive, f.files)
	sum := sha256.Sum256(data)
	if f.badSum {
		sum[0] ^= 0xff
	}
	sums := hex.EncodeToString(sum[:]) + "  " + f.archive + "\n"
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": f.tag, "html_url": srv.URL + "/release",
			"assets": []map[string]string{
				{"name": f.archive, "browser_download_url": srv.URL + "/dl/" + f.archive},
				{"name": "SHA256SUMS", "browser_download_url": srv.URL + "/dl/SHA256SUMS"},
			},
		})
	})
	mux.HandleFunc("/dl/"+f.archive, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(data) })
	mux.HandleFunc("/dl/SHA256SUMS", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(sums)) })
	t.Cleanup(srv.Close)
	return srv
}

func buildArchive(t *testing.T, name string, files map[string]string) []byte {
	t.Helper()
	folder := strings.TrimSuffix(strings.TrimSuffix(name, ".zip"), ".tar.gz") + "/"
	var b bytes.Buffer
	if strings.HasSuffix(name, ".zip") {
		zw := zip.NewWriter(&b)
		for n, c := range files {
			w, err := zw.Create(folder + n)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte(c))
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: folder, Typeflag: tar.TypeDir, Mode: 0o755})
	for n, c := range files {
		_ = tw.WriteHeader(&tar.Header{Name: folder + n, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(c))})
		_, _ = tw.Write([]byte(c))
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// installed writes an old cockpit, and with server a cockpit-todo-server, in a folder of their own.
func installed(t *testing.T, goos string, server bool) (exe string) {
	t.Helper()
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	dir := t.TempDir()
	exe = filepath.Join(dir, "cockpit"+ext)
	if err := os.WriteFile(exe, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	if server {
		if err := os.WriteFile(filepath.Join(dir, "cockpit-todo-server"+ext), []byte("old server"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return exe
}

func newUpdater(srv *httptest.Server, current, goos, exe string) (updater, *bytes.Buffer) {
	var out bytes.Buffer
	return updater{api: srv.URL, client: srv.Client(), current: current, goos: goos, goarch: "amd64", exe: exe, out: &out}, &out
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUpdateReplacesTheBinaryAndItsServer(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		t.Run(goos, func(t *testing.T) {
			ext, archive := "", "cockpit-v0.3.0-"+goos+"-amd64.tar.gz"
			if goos == "windows" {
				ext, archive = ".exe", "cockpit-v0.3.0-windows-amd64.zip"
			}
			srv := fakeRelease{tag: "v0.3.0", archive: archive, files: map[string]string{
				"cockpit" + ext: "new", "cockpit-todo-server" + ext: "new server", "README.md": "readme"}}.serve(t)
			exe := installed(t, goos, true)
			u, out := newUpdater(srv, "v0.2.1", goos, exe)
			if err := u.run(false, false); err != nil {
				t.Fatal(err)
			}
			if read(t, exe) != "new" || read(t, filepath.Join(filepath.Dir(exe), "cockpit-todo-server"+ext)) != "new server" {
				t.Fatal("the files were not replaced")
			}
			if runtime.GOOS != "windows" {
				if fi, _ := os.Stat(exe); fi.Mode().Perm() != 0o755 {
					t.Fatalf("mode %v", fi.Mode().Perm())
				}
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "README.md")); err == nil {
				t.Fatal("only the programs should be written")
			}
			if !strings.Contains(out.String(), "v0.2.1 → v0.3.0") {
				t.Fatalf("output %q", out.String())
			}
			old := exe + ".old"
			if _, err := os.Stat(old); (err == nil) != (goos == "windows") {
				t.Fatalf("the old program moves aside only on Windows: %v", err)
			}
			// The next run removes what was moved aside.
			if err := u.run(true, false); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(old); err == nil {
				t.Fatal(".old was not removed")
			}
		})
	}
}

func TestUpdateLeavesAMissingServerMissing(t *testing.T) {
	srv := fakeRelease{tag: "v0.3.0", archive: "cockpit-v0.3.0-linux-amd64.tar.gz",
		files: map[string]string{"cockpit": "new", "cockpit-todo-server": "new server"}}.serve(t)
	exe := installed(t, "linux", false)
	u, _ := newUpdater(srv, "v0.2.1", "linux", exe)
	if err := u.run(false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "cockpit-todo-server")); err == nil {
		t.Fatal("cockpit-todo-server should be updated only where it was installed")
	}
}

func TestUpdateWhenAlreadyLatest(t *testing.T) {
	srv := fakeRelease{tag: "v0.2.1", archive: "cockpit-v0.2.1-linux-amd64.tar.gz", files: map[string]string{"cockpit": "new"}}.serve(t)
	exe := installed(t, "linux", false)
	for _, current := range []string{"v0.2.1", "v0.10.0"} {
		u, out := newUpdater(srv, current, "linux", exe)
		if err := u.run(false, false); err != nil || !strings.Contains(out.String(), "is the latest release") {
			t.Fatalf("%s: %v %q", current, err, out.String())
		}
	}
	if read(t, exe) != "old" {
		t.Fatal("nothing should change")
	}
}

func TestUpdateCheckChangesNothing(t *testing.T) {
	srv := fakeRelease{tag: "v0.3.0", archive: "cockpit-v0.3.0-linux-amd64.tar.gz", files: map[string]string{"cockpit": "new"}}.serve(t)
	exe := installed(t, "linux", false)
	u, out := newUpdater(srv, "v0.2.1", "linux", exe)
	if err := u.run(true, false); err != nil || !strings.Contains(out.String(), "v0.3.0 is out") {
		t.Fatalf("%v %q", err, out.String())
	}
	if read(t, exe) != "old" {
		t.Fatal("-check should change nothing")
	}
}

func TestUpdateRefusesABadChecksum(t *testing.T) {
	srv := fakeRelease{tag: "v0.3.0", archive: "cockpit-v0.3.0-linux-amd64.tar.gz", files: map[string]string{"cockpit": "new"}, badSum: true}.serve(t)
	exe := installed(t, "linux", false)
	u, _ := newUpdater(srv, "v0.2.1", "linux", exe)
	if err := u.run(false, false); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("err %v", err)
	}
	if read(t, exe) != "old" {
		t.Fatal("a download that does not match should change nothing")
	}
}

func TestUpdateWithoutABuildForThisPlatform(t *testing.T) {
	srv := fakeRelease{tag: "v0.3.0", archive: "cockpit-v0.3.0-darwin-arm64.tar.gz", files: map[string]string{"cockpit": "new"}}.serve(t)
	u, _ := newUpdater(srv, "v0.2.1", "linux", installed(t, "linux", false))
	if err := u.run(false, false); err == nil || !strings.Contains(err.Error(), "no build for linux/amd64") {
		t.Fatalf("err %v", err)
	}
}

func TestUpdateRefusesASourceBuildUnlessForced(t *testing.T) {
	srv := fakeRelease{tag: "v0.3.0", archive: "cockpit-v0.3.0-linux-amd64.tar.gz", files: map[string]string{"cockpit": "new"}}.serve(t)
	for _, current := range []string{"dev", "v0.2.1-4-g1234abc"} {
		exe := installed(t, "linux", false)
		u, _ := newUpdater(srv, current, "linux", exe)
		if err := u.run(false, false); err == nil || !strings.Contains(err.Error(), "built from source") {
			t.Fatalf("%s: err %v", current, err)
		}
		if err := u.run(false, true); err != nil || read(t, exe) != "new" {
			t.Fatalf("%s with -force: %v", current, err)
		}
	}
}

func TestUpdateLeavesTheMacAppAlone(t *testing.T) {
	srv := fakeRelease{tag: "v0.3.0", archive: "cockpit-v0.3.0-darwin-arm64.tar.gz", files: map[string]string{"cockpit": "new"}}.serve(t)
	dir := filepath.Join(t.TempDir(), "Agent Cockpit.app", "Contents", "MacOS")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "cockpit")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	u, _ := newUpdater(srv, "v0.2.1", "darwin", exe)
	u.goarch = "arm64"
	if err := u.run(false, false); err == nil || !strings.Contains(err.Error(), "Agent-Cockpit-v0.3.0-macos.zip") {
		t.Fatalf("err %v", err)
	}
	if read(t, exe) != "old" {
		t.Fatal("the app should not be changed")
	}
}

func TestUpdateLeavesAnAptInstallToApt(t *testing.T) {
	srv := fakeRelease{tag: "v0.3.0", archive: "cockpit-v0.3.0-linux-amd64.tar.gz", files: map[string]string{"cockpit": "new"}}.serve(t)
	exe := installed(t, "", false)
	u, out := newUpdater(srv, "v0.2.1", "linux", exe)
	u.dpkgList = filepath.Join(t.TempDir(), "agent-cockpit.list")
	if err := os.WriteFile(u.dpkgList, []byte("/.\n/usr/bin\n"+exe+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := u.run(false, true); err != nil {
		t.Fatal(err)
	}
	if read(t, exe) != "old" {
		t.Fatal("a file apt installed was replaced")
	}
	if !strings.Contains(out.String(), "apt install --only-upgrade agent-cockpit") {
		t.Fatalf("output %q", out.String())
	}
}
