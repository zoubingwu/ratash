package cli

import (
	"fmt"
	"strings"
)

const placementUsage = "<--prepend|--append|--before <BEFORE>|--after <AFTER>>"

func (a argument) label() string {
	if a.name == "node" && strings.HasPrefix(a.description, "Optional") {
		return "[NODE]"
	}
	if a.name == "subscription_url" {
		return "[SUBSCRIPTION_URL]"
	}
	if a.name == "topic" {
		return "[TOPIC]"
	}
	return "<" + strings.ToUpper(a.name) + ">"
}

func (c command) usage(options string) string {
	u := "ratash"
	if c.path == "" {
		return u + " [COMMAND]"
	}
	u += " " + c.path
	if c.path != "help" {
		if c.operation == "" {
			return u + " <COMMAND>"
		}
		if options != "" {
			u += " " + options
		}
		switch c.operation {
		case "rule_add":
			u += " " + placementUsage
		case "config_import":
			u += " --stdin --expected-generation <GENERATION>"
		case "proxy_select":
			u += " --expected-generation <GENERATION>"
		}
	}
	for _, a := range c.args {
		u += " " + a.label()
	}
	return u
}

func (c command) options(long bool) []argument {
	var opts []argument
	switch c.operation {
	case "run_delay_probe":
		opts = []argument{{"    --wait", "Wait up to 30 seconds for new results"}, {"    --expected-generation <GENERATION>", "Reject a different Runtime Generation"}}
	case "config_import":
		opts = []argument{{"    --stdin", "Read the complete local YAML layer from standard input"}}
	case "profile_add":
		opts = []argument{{"    --stdin", "Read a single Subscription URL from standard input instead of an argument"}}
	case "rule_add":
		opts = []argument{
			{"    --prepend", "Insert before every existing rule"},
			{"    --append", "Insert after every existing rule"},
			{"    --before <BEFORE>", "Insert before this exact, complete Rule String"},
			{"    --after <AFTER>", "Insert after this exact, complete Rule String"},
		}
	case "follow_logs":
		opts = []argument{{"    --follow", "Continue streaming until interrupted"}}
	}
	opts = append(opts, c.queryOptions()...)
	if c.output == "preflight" {
		opts = append(opts, argument{"    --check-host <HOST>", "Require a successful HTTPS check for this host on preview and apply"}, argument{"    --dry-run", "Validate without issuing an apply ID"}, argument{"    --expected-generation <GENERATION>", "Reject a different Runtime Generation"})
	}
	if c.operation != "" {
		opts = append(opts, argument{"    --json", "Emit a versioned JSON document or NDJSON stream"})
	}
	help := "Print help"
	if c.path == "help" {
		if long {
			help += " (see a summary with '-h')"
		} else {
			help += " (see more with '--help')"
		}
	}
	opts = append(opts, argument{"-h, --help", help})
	if c.path == "" {
		opts = append(opts, argument{"-V, --version", "Print version"})
	}
	return opts
}

func (c command) children(long bool) []argument {
	prefix := ""
	if c.path != "" {
		prefix = c.path + " "
	}
	var result []argument
	for _, child := range commands {
		name, ok := strings.CutPrefix(child.path, prefix)
		if ok && name != "" && !strings.Contains(name, " ") {
			result = append(result, argument{name, child.description})
		}
	}
	if long && c.path != "" && len(result) > 0 {
		result = append(result, argument{"help", "Print this message or the help of the given subcommand(s)"})
	}
	return result
}

func section(b *strings.Builder, name string, rows []argument, long bool) {
	if len(rows) == 0 {
		return
	}
	fmt.Fprintf(b, "\n%s:\n", name)
	width := 0
	for _, row := range rows {
		width = max(width, len(row.name))
	}
	for i, row := range rows {
		if long {
			if i > 0 {
				b.WriteByte('\n')
			}
			fmt.Fprintf(b, "  %s\n          %s\n", row.name, row.description)
		} else {
			fmt.Fprintf(b, "  %-*s  %s\n", width, row.name, row.description)
		}
	}
}

func (c command) render(long bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\nUsage: %s\n", c.description, c.usage("[OPTIONS]"))
	if c.operation == "" || c.path == "logs" {
		section(&b, "Commands", c.children(long), false)
	}
	var args []argument
	for _, a := range c.args {
		desc := a.description
		if a.name == "topic" {
			if long {
				desc += "\n\n          Possible values:\n          - agent: Stable operation guidance for AI Agents and scripts"
			} else {
				desc += " [possible values: agent]"
			}
		}
		args = append(args, argument{a.label(), desc})
	}
	section(&b, "Arguments", args, long)
	section(&b, "Options", c.options(long), long)
	if c.output == "preflight" {
		b.WriteString("\n" + previewHelp + "\n")
	}
	if c.path == "help" {
		b.WriteString("\nUsage: " + agentUsage + "\n")
	}
	if c.path == "" {
		b.WriteString("\nFor automation guidance, run: ratash help agent\n")
	}
	return b.String()
}
