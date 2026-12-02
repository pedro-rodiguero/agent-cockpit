package tui

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"github.com/pedro-rodiguero/agent-cockpit/internal/mux"
)

// sshHosts lists the hosts ssh knows by name: every Host of ~/.ssh/config and the files it includes, in
// the order written, then the hosts of ~/.ssh/known_hosts not already listed. Patterns (*, ?, !) are left
// out, and so are known_hosts lines that are hashed or carry a port, since their name cannot be typed.
func sshHosts(home string) []string {
	dir := filepath.Join(home, ".ssh")
	seen := map[string]bool{}
	var hosts []string
	add := func(h string) {
		if h != "" && !seen[h] {
			seen[h] = true
			hosts = append(hosts, h)
		}
	}
	for _, h := range configHosts(filepath.Join(dir, "config"), dir, home, 0) {
		add(h)
	}
	for _, h := range knownHosts(filepath.Join(dir, "known_hosts")) {
		add(h)
	}
	return hosts
}

// sshIncludeDepth is how deep Include may nest, as in ssh itself.
const sshIncludeDepth = 16

// configHosts reads the Host names of one ssh config file and, where it says Include, of the files it
// names: relative to ~/.ssh, with ~ and globs expanded.
func configHosts(path, sshDir, home string, depth int) []string {
	if depth > sshIncludeDepth {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var hosts []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		keyword, args := configLine(sc.Text())
		switch keyword {
		case "host":
			for _, h := range args {
				if !strings.ContainsAny(h, "*?!") {
					hosts = append(hosts, h)
				}
			}
		case "include":
			for _, pat := range args {
				if strings.HasPrefix(pat, "~/") {
					pat = filepath.Join(home, pat[2:])
				} else if !filepath.IsAbs(pat) {
					pat = filepath.Join(sshDir, pat)
				}
				files, _ := filepath.Glob(pat)
				for _, inc := range files {
					hosts = append(hosts, configHosts(inc, sshDir, home, depth+1)...)
				}
			}
		}
	}
	return hosts
}

// configLine splits a line of an ssh config into its keyword, lower case, and its arguments. The keyword
// may be followed by spaces or by "=", and an argument may be quoted.
func configLine(line string) (string, []string) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' {
		return "", nil
	}
	end := strings.IndexAny(line, " \t=")
	if end < 0 {
		return strings.ToLower(line), nil
	}
	keyword := strings.ToLower(line[:end])
	rest := strings.TrimLeft(line[end:], " \t")
	rest = strings.TrimLeft(strings.TrimPrefix(rest, "="), " \t")
	var args []string
	for rest != "" {
		var arg string
		if rest[0] == '"' {
			if q := strings.IndexByte(rest[1:], '"'); q >= 0 {
				arg, rest = rest[1:q+1], rest[q+2:]
			} else {
				arg, rest = rest[1:], ""
			}
		} else if sp := strings.IndexAny(rest, " \t"); sp >= 0 {
			arg, rest = rest[:sp], rest[sp:]
		} else {
			arg, rest = rest, ""
		}
		if arg != "" {
			args = append(args, arg)
		}
		rest = strings.TrimLeft(rest, " \t")
	}
	return keyword, args
}

// knownHosts reads the host names of a known_hosts file: the first field of each line, which may name
// several hosts separated by commas.
func knownHosts(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var hosts []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") || strings.HasPrefix(fields[0], "@") {
			continue
		}
		for _, h := range strings.Split(fields[0], ",") {
			if h != "" && !strings.HasPrefix(h, "|") && !strings.HasPrefix(h, "[") && !strings.ContainsAny(h, "*?!") {
				hosts = append(hosts, h)
			}
		}
	}
	return hosts
}

// hostMatches lists the hosts that start with what was typed, case ignored, then those that only
// contain it.
func hostMatches(hosts []string, typed string) []string {
	if typed == "" {
		return append([]string(nil), hosts...)
	}
	var starts, contains []string
	low := strings.ToLower(typed)
	for _, h := range hosts {
		switch {
		case hasPrefixFold(h, typed):
			starts = append(starts, h)
		case strings.Contains(strings.ToLower(h), low):
			contains = append(contains, h)
		}
	}
	return append(starts, contains...)
}

// sshArgs turns what was typed in the host field into ssh's arguments: a host, or a whole command line
// such as "-p 2222 user@host", with or without "ssh" in front.
func sshArgs(typed string) []string {
	f := strings.Fields(typed)
	if len(f) > 0 && f[0] == "ssh" {
		f = f[1:]
	}
	return f
}

// paneSSH is the SSH connection a pane holds: the one it was started for, or the ssh a shell runs.
func paneSSH(p mux.PaneInfo) (sshCommand, bool) {
	if p.Agent == "ssh" {
		return parseSSH("ssh " + strings.Join(p.Args, " "))
	}
	return parseSSH(p.Foreground)
}
