package tui

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/pedro-rodiguero/agent-cockpit/internal/mux"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSSHHostsReadsConfigIncludesAndKnownHosts(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".ssh", "config"), `
Include ~/.colima/ssh_config
Include conf.d/*

Host *
  ServerAliveInterval 30
# Host commented-out
Host lodge-vps
  HostName 10.0.0.1
Host kali kali-pentest !kali-old
Host=equals
  Host "quoted name"
Match host bastion
`)
	writeFile(t, filepath.Join(home, ".colima", "ssh_config"), "Host colima\n  HostName 127.0.0.1\n")
	writeFile(t, filepath.Join(home, ".ssh", "conf.d", "work"), "Host build-?? db\n")
	writeFile(t, filepath.Join(home, ".ssh", "known_hosts"), strings.Join([]string{
		"lodge-vps,10.0.0.1 ssh-ed25519 AAAA",
		"|1|hash=|hash= ssh-ed25519 AAAA",
		"[git.example.com]:2222 ssh-ed25519 AAAA",
		"@cert-authority *.example.com ssh-ed25519 AAAA",
		"# a comment",
		"old.example.com ssh-rsa AAAA",
	}, "\n"))

	want := []string{"colima", "db", "lodge-vps", "kali", "kali-pentest", "equals", "quoted name", "10.0.0.1", "old.example.com"}
	if got := sshHosts(home); !reflect.DeepEqual(got, want) {
		t.Fatalf("hosts\n got %q\nwant %q", got, want)
	}
}

func TestSSHHostsWithoutAnSSHFolder(t *testing.T) {
	if got := sshHosts(t.TempDir()); len(got) != 0 {
		t.Fatalf("got %q", got)
	}
}

func TestSSHIncludeLoopEnds(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".ssh", "config"), "Host a\nInclude config\n")
	if got := sshHosts(home); len(got) != 1 || got[0] != "a" {
		t.Fatalf("got %q", got)
	}
}

func TestHostMatchesPutsPrefixFirst(t *testing.T) {
	hosts := []string{"client-vps", "Lodge-desk", "lodge-vps", "halo"}
	if got, want := hostMatches(hosts, "lo"), []string{"Lodge-desk", "lodge-vps", "halo"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := hostMatches(hosts, ""); !reflect.DeepEqual(got, hosts) {
		t.Fatalf("empty query: %q", got)
	}
}

func TestSSHArgs(t *testing.T) {
	for typed, want := range map[string][]string{
		"  host ":              {"host"},
		"ssh -p 2222 me@host":  {"-p", "2222", "me@host"},
		"-L 5432:db:5432 host": {"-L", "5432:db:5432", "host"},
		"":                     nil,
	} {
		if got := sshArgs(typed); len(got)+len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %q want %q", typed, got, want)
		}
	}
}

func TestNewPaneConnectsOverSSH(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeFile(t, filepath.Join(home, ".ssh", "config"), "Host lodge-vps\nHost lodge-desk\nHost oracle\n")
	a, fs := appWithPane()
	a.launchers = []launcher{{label: "claude", agent: "claude"}, {label: "ssh", agent: "ssh"}}
	press(a, "n")
	dir := string(a.prompt.text)

	press(a, "\x1b[C") // → to ssh
	pr := a.prompt
	if !pr.ssh || string(pr.text) != "" {
		t.Fatalf("ssh chosen: ssh=%v text %q", pr.ssh, string(pr.text))
	}
	if want := []string{"lodge-vps", "lodge-desk", "oracle"}; !reflect.DeepEqual(pr.matches, want) {
		t.Fatalf("all hosts listed: %q", pr.matches)
	}
	line, _ := a.promptLine(160, 0)
	if plain := ansi.Strip(line); !strings.Contains(plain, "host ▸") || !strings.Contains(plain, "oracle") || strings.Contains(plain, "oracle/") {
		t.Fatalf("prompt line: %q", plain)
	}

	press(a, "\x1b[D") // back to claude gives the folder back
	if string(a.prompt.text) != dir || a.prompt.ssh {
		t.Fatalf("back to claude: %q", string(a.prompt.text))
	}
	press(a, "\x1b[C", "lo", "\t") // tab completes as far as both lodge hosts agree
	if got := string(a.prompt.text); got != "lodge-" {
		t.Fatalf("tab: %q", got)
	}
	press(a, "v", "\t", "\r")
	sp := fs.ops(mux.OpSpawn)
	if len(sp) != 1 || sp[0].Agent != "ssh" || !reflect.DeepEqual(sp[0].Args, []string{"lodge-vps"}) {
		t.Fatalf("spawned %+v", sp)
	}
	if a.prompt != nil {
		t.Fatal("prompt still open")
	}
}

func TestSSHPaneIsNamedForItsHostAndReconnects(t *testing.T) {
	a, fs := appWithPane()
	pn := mux.PaneInfo{ID: "p2", Agent: "ssh", Args: []string{"-p", "2222", "me@box"}, Cwd: "/tmp", Exited: true}
	if got := (tile{pane: &pn}).name(); got != "box" {
		t.Fatalf("name %q", got)
	}
	a.reopen(tile{pane: &pn})
	sp := fs.ops(mux.OpSpawn)
	if len(sp) != 1 || sp[0].Agent != "ssh" || !reflect.DeepEqual(sp[0].Args, pn.Args) {
		t.Fatalf("reopen spawned %+v", sp)
	}
}
