package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zoubingwu/ratash"
)

//go:generate go test -count=1 -run TestReleaseAssets -args -write-man
var writeMan = flag.Bool("write-man", false, "Regenerate the installed Ratash manual pages")

func manualPage(c command) string {
	name := strings.TrimSpace("ratash " + c.path)
	title := strings.ReplaceAll(name, " ", "-")
	escape := strings.NewReplacer("-", `\-`, "'", `\*(Aq`).Replace
	bold := func(s string) string { return `\fB` + escape(s) + `\fR` }
	var synopsis, details strings.Builder
	synopsis.WriteString(bold(name))
	for _, o := range c.options(true) {
		parts := strings.Split(strings.TrimSpace(o.name), ", ")
		var value string
		for i, s := range parts {
			flag, arg, _ := strings.Cut(s, " ")
			if arg != "" {
				value = ` \fI` + arg + `\fR`
			}
			parts[i] = bold(flag)
		}
		generation := parts[0] == bold("--expected-generation")
		if c.operation == "proxy_select" && generation || c.operation == "config_import" && (generation || parts[0] == bold("--stdin")) {
			fmt.Fprintf(&synopsis, " %s%s", parts[0], value)
		} else {
			fmt.Fprintf(&synopsis, " [%s]", strings.Join(parts, "|"))
		}
		fmt.Fprintf(&details, ".TP\n%s%s\n%s\n", strings.Join(parts, ", "), value, escape(o.description))
	}
	for _, a := range c.args {
		label := a.label()
		token := label[:1] + `\fI` + strings.ToUpper(a.name) + `\fR` + label[len(label)-1:]
		fmt.Fprintf(&synopsis, " %s", token)
		fmt.Fprintf(&details, ".TP\n%s\n%s\n", token, escape(a.description))
		if a.name == "topic" {
			details.WriteString(`.sp
\fIPossible values:\fR
.RS 14
.IP \(bu 2
agent [routing|troubleshooting] [\-\-json]: Stable operation guidance for AI Agents and scripts
.RE
`)
		}
	}
	if children := c.children(false); len(children) != 0 {
		if c.path == "" || c.path == "logs" {
			synopsis.WriteString(` [\fIsubcommands\fR]`)
		} else {
			synopsis.WriteString(` <\fIsubcommands\fR>`)
		}
		details.WriteString(".SH SUBCOMMANDS\n")
		for _, child := range children {
			fmt.Fprintf(&details, ".TP\n%s(1)\n%s\n", escape(title+"-"+child.name), escape(child.description))
		}
	}
	if c.output == "preflight" {
		fmt.Fprintf(&details, ".SH PREFLIGHT\n%s\n", escape(previewHelp))
	}
	if c.path == "" {
		fmt.Fprintf(&details, ".SH EXTRA\nFor automation guidance, run: ratash help agent\n.SH VERSION\nv%s\n", ratash.Version)
	}
	return fmt.Sprintf(`.ie \n(.g .ds Aq \(aq
.el .ds Aq '
.TH %s 1 2026-08-01 "Ratash %s" "Ratash User Commands"
.SH NAME
%s \- %s
.SH SYNOPSIS
%s
.SH DESCRIPTION
%s
.SH OPTIONS
%s`, strings.ToUpper(title), ratash.Version, escape(title), escape(c.description), synopsis.String(), escape(c.description), details.String())
}

func TestReleaseAssets(t *testing.T) {
	root := "../../packaging/generated"
	read := func(path string) string {
		b, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	bash := read("completions/ratash.bash")
	zsh := read("completions/_ratash")
	fish := read("completions/ratash.fish")
	for _, c := range commands {
		path := strings.TrimSpace("ratash " + c.path)
		file := "man/man1/" + strings.ReplaceAll(path, " ", "-") + ".1"
		page := manualPage(c)
		if *writeMan {
			if err := os.WriteFile(filepath.Join(root, file), []byte(page), 0644); err != nil {
				t.Fatal(err)
			}
		} else if read(file) != page {
			t.Errorf("%s is stale, run go generate ./internal/cli", file)
		}
		key := strings.ReplaceAll(path, " ", "__subcmd__")
		_, block, ok := strings.Cut(bash, "        "+key+")\n")
		options, _, _ := strings.Cut(block, "\n")
		if !ok || !strings.Contains(zsh, "_"+key+"_commands()") || c.path != "" && !strings.Contains(fish, c.description) {
			t.Errorf("missing shell completion for %s", path)
		}
		for _, o := range c.options(false) {
			_, long, found := strings.Cut(o.name, "--")
			name, _, _ := strings.Cut(long, " ")
			if !found || !strings.Contains(options, "--"+name) || !strings.Contains(zsh, "--"+name) || !strings.Contains(fish, "-l "+name+" ") {
				t.Errorf("missing completion for %s --%s", path, name)
			}
		}
	}
}
