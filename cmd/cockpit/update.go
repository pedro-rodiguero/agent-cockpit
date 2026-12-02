package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const releasesAPI = "https://api.github.com/repos/pedro-rodiguero/agent-cockpit"

// maxDownload bounds what an update reads from the network: a release archive is a few megabytes.
const maxDownload = 200 << 20

// updater replaces the cockpit binary with the one in the latest release.
type updater struct {
	api    string // the repository's API URL; COCKPIT_UPDATE_URL replaces it
	token  string // GITHUB_TOKEN, sent to the API only, so a shared address is not rate limited
	client *http.Client
	// What is running and where: the version this binary was built as, its platform, and the
	// executable to replace.
	current, goos, goarch, exe string
	out                        io.Writer
	// dpkgList is the list of files the agent-cockpit package installed, to leave an apt install to apt.
	dpkgList string
}

// dpkgList is where dpkg records the files of the agent-cockpit package.
const dpkgList = "/var/lib/dpkg/info/agent-cockpit.list"

// aptUpgrade is how a cockpit installed with apt is updated.
const aptUpgrade = "sudo apt update && sudo apt install --only-upgrade agent-cockpit"

// fromApt says whether the agent-cockpit package installed the running cockpit.
func (u updater) fromApt() bool {
	if u.dpkgList == "" {
		return false
	}
	list, err := os.ReadFile(u.dpkgList)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(list), "\n") {
		if line == u.exe {
			return true
		}
	}
	return false
}

type release struct {
	Tag    string `json:"tag_name"`
	URL    string `json:"html_url"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func runUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	check := fs.Bool("check", false, "")
	force := fs.Bool("force", false, "")
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	_ = fs.Parse(args)
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return fmt.Errorf("cannot tell where cockpit is installed: %w", err)
	}
	api := releasesAPI
	if v := os.Getenv("COCKPIT_UPDATE_URL"); v != "" {
		api = strings.TrimRight(v, "/")
	}
	u := updater{api: api, token: os.Getenv("GITHUB_TOKEN"), client: &http.Client{Timeout: 2 * time.Minute},
		current: version, goos: runtime.GOOS, goarch: runtime.GOARCH, exe: exe, out: os.Stdout, dpkgList: dpkgList}
	return u.run(*check, *force)
}

func (u updater) run(check, force bool) error {
	_ = os.Remove(u.exe + ".old") // what the last update on Windows could not remove while it ran
	rel, err := u.latest()
	if err != nil {
		return err
	}
	released := isRelease(u.current)
	if released && !newer(rel.Tag, u.current) {
		fmt.Fprintf(u.out, "cockpit %s is the latest release\n", u.current)
		return nil
	}
	if u.fromApt() {
		// Replacing a file apt installed would leave apt believing in a version that is not there.
		fmt.Fprintf(u.out, "cockpit %s is out: this is %s, installed with apt · update it with apt:\n  %s\n", rel.Tag, u.current, aptUpgrade)
		return nil
	}
	if check {
		if released {
			fmt.Fprintf(u.out, "cockpit %s is out: this is %s · cockpit update installs it\n", rel.Tag, u.current)
		} else {
			fmt.Fprintf(u.out, "the latest release is %s; this cockpit was built from source (%s)\n", rel.Tag, u.current)
		}
		return nil
	}
	if !released && !force {
		return fmt.Errorf("this cockpit was built from source (%s): update it from its checkout, or pass -force to replace it with %s", u.current, rel.Tag)
	}
	if strings.Contains(filepath.ToSlash(u.exe), ".app/Contents/") {
		// Changing a file inside the app breaks its signature, and macOS would refuse to open it.
		return fmt.Errorf("cockpit runs from inside Agent Cockpit.app, which cannot be changed in place: download Agent-Cockpit-%s-macos.zip from %s, or run scripts/install.sh from a checkout", rel.Tag, rel.URL)
	}

	ext, exe := ".tar.gz", ""
	if u.goos == "windows" {
		ext, exe = ".zip", ".exe"
	}
	name := "cockpit-" + rel.Tag + "-" + u.goos + "-" + u.goarch + ext
	archiveURL, sumsURL := rel.asset(name), rel.asset("SHA256SUMS")
	if archiveURL == "" {
		return fmt.Errorf("release %s has no build for %s/%s (%s)", rel.Tag, u.goos, u.goarch, name)
	}
	if sumsURL == "" {
		return fmt.Errorf("release %s has no SHA256SUMS to check the download against", rel.Tag)
	}
	archive, err := u.get(archiveURL, false)
	if err != nil {
		return err
	}
	sums, err := u.get(sumsURL, false)
	if err != nil {
		return err
	}
	if err := verify(archive, sums, name); err != nil {
		return err
	}

	dir := filepath.Dir(u.exe)
	wanted := map[string]string{"cockpit" + exe: u.exe}
	if server := filepath.Join(dir, "cockpit-todo-server"+exe); fileExists(server) {
		wanted["cockpit-todo-server"+exe] = server
	}
	files, err := extract(archive, ext, wanted)
	if err != nil {
		return err
	}
	for base, target := range wanted {
		if err := u.replace(target, files[base]); err != nil {
			return err
		}
	}
	fmt.Fprintf(u.out, "updated cockpit %s → %s in %s\n", u.current, rel.Tag, dir)
	fmt.Fprintln(u.out, "Open dashboards keep the old version until you restart them. The pane server keeps your panes; when the new version needs a newer one, a new dashboard restarts it once its last pane closes.")
	return nil
}

func (u updater) latest() (release, error) {
	var rel release
	data, err := u.get(u.api+"/releases/latest", true)
	if err != nil {
		return rel, err
	}
	if err := json.Unmarshal(data, &rel); err != nil || rel.Tag == "" {
		return rel, errors.New("could not read the latest release from GitHub")
	}
	return rel, nil
}

func (u updater) get(url string, api bool) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if api {
		req.Header.Set("Accept", "application/vnd.github+json")
		if u.token != "" {
			req.Header.Set("Authorization", "Bearer "+u.token)
		}
	}
	res, err := u.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach GitHub: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxDownload+1))
	if err == nil && len(data) > maxDownload {
		err = fmt.Errorf("%s is larger than a release should be", url)
	}
	return data, err
}

func (r release) asset(name string) string {
	for _, a := range r.Assets {
		if a.Name == name {
			return a.URL
		}
	}
	return ""
}

// verify checks data against its line in a sha256sum listing.
func verify(data, sums []byte, name string) error {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			got := sha256.Sum256(data)
			if !strings.EqualFold(hex.EncodeToString(got[:]), f[0]) {
				return fmt.Errorf("%s does not match its SHA-256 in SHA256SUMS: nothing was changed", name)
			}
			return nil
		}
	}
	return fmt.Errorf("SHA256SUMS lists no %s: nothing was changed", name)
}

// extract reads the files wanted, by base name, out of a release archive, where they sit in one folder.
func extract(archive []byte, ext string, wanted map[string]string) (map[string][]byte, error) {
	files := map[string][]byte{}
	take := func(name string, r io.Reader) error {
		base := path.Base(name)
		if _, ok := wanted[base]; !ok || files[base] != nil {
			return nil
		}
		data, err := io.ReadAll(io.LimitReader(r, maxDownload))
		files[base] = data
		return err
	}
	if ext == ".zip" {
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, fmt.Errorf("reading the release archive: %w", err)
		}
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			err = take(f.Name, rc)
			rc.Close()
			if err != nil {
				return nil, err
			}
		}
	} else {
		gz, err := gzip.NewReader(bytes.NewReader(archive))
		if err != nil {
			return nil, fmt.Errorf("reading the release archive: %w", err)
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("reading the release archive: %w", err)
			}
			if h.Typeflag == tar.TypeReg {
				if err := take(h.Name, tr); err != nil {
					return nil, err
				}
			}
		}
	}
	for base := range wanted {
		if len(files[base]) == 0 {
			return nil, fmt.Errorf("the release archive has no %s", base)
		}
	}
	return files, nil
}

// replace puts data in place of target in one step: written next to it, then renamed over it. Windows
// will not replace a program while it runs, but lets it be renamed, so there the old one moves aside
// to <name>.old, removed by the next update.
func (u updater) replace(target string, data []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".cockpit-update-*")
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("cannot write to %s: run cockpit update with sudo, or reinstall cockpit somewhere you can write", dir)
		}
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o755)
	}
	if err == nil && u.goos == "windows" {
		_ = os.Remove(target + ".old")
		err = os.Rename(target, target+".old")
	}
	if err == nil {
		err = os.Rename(tmp.Name(), target)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("replacing %s: %w", target, err)
	}
	return nil
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

var releaseVersion = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// isRelease reports whether v names a release, as release builds do; a build from a checkout says
// what git describe says, or dev.
func isRelease(v string) bool { return releaseVersion.MatchString(v) }

// newer reports whether release tag a comes after release tag b.
func newer(a, b string) bool {
	pa, pb := releaseVersion.FindStringSubmatch(a), releaseVersion.FindStringSubmatch(b)
	if pa == nil || pb == nil {
		return a != b
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			return x > y
		}
	}
	return false
}
