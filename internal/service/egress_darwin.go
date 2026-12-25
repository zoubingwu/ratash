package service

import (
	"context"
	"net"
	"os/exec"
	"strings"
	"time"
)

func trialInterface(ctx context.Context) string {
	// The TUN captures more specific prefixes, leaving the default intact.
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	for _, family := range []string{"-inet", "-inet6"} {
		cmd := exec.CommandContext(ctx, "/sbin/route", "-n", "get", family, "default")
		cmd.Env = []string{"LC_ALL=C"}
		out, err := cmd.Output()
		if err != nil {
			continue
		}
		for line := range strings.Lines(string(out)) {
			if name, ok := strings.CutPrefix(strings.TrimSpace(line), "interface:"); ok {
				link, err := net.InterfaceByName(strings.TrimSpace(name))
				if err == nil && link.Flags&(net.FlagUp|net.FlagLoopback|net.FlagPointToPoint) == net.FlagUp {
					return link.Name
				}
			}
		}
	}
	return ""
}
