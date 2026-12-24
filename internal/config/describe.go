package config

import (
	"fmt"
	"net/url"
	"strings"
)

type Setting struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

func resolver(name string) string {
	if u, err := url.Parse(name); err == nil && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	if strings.ContainsAny(name, "@?#/") {
		return "Custom resolver"
	}
	return name
}

type Section struct {
	Title string    `json:"title"`
	Rows  []Setting `json:"rows"`
}

// Only project displayable settings. Controller secrets, subscription URLs,
// provider payloads and proxy credentials never enter a configuration response.
func Describe(raw []byte) ([]Section, error) {
	m, err := parse(raw)
	if err != nil {
		return nil, err
	}
	var sections []Section
	section := func(title string, fields doc, keys ...string) {
		s := Section{Title: title}
		for _, key := range keys {
			k, label, _ := strings.Cut(key, "|")
			v, ok := fields[k]
			var text string
			switch val := v.(type) {
			case bool:
				text = "Off"
				if val {
					text = "On"
				}
			case string:
				text = val
				if strings.Contains(k, "nameserver") || k == "fallback" {
					text = resolver(val)
				}
			case int:
				text = fmt.Sprint(val)
			case []any:
				var items []string
				for _, item := range val {
					name, ok := item.(string)
					if !ok {
						continue
					}
					items = append(items, resolver(name))
					if len(items) >= 16 {
						break
					}
				}
				text = strings.Join(items, ", ")
				if text == "" {
					text = "None"
				}
			default:
				if !ok && strings.HasSuffix(k, "port") {
					text = "Off"
				} else {
					continue
				}
			}
			if len(text) > 1024 {
				text = "Custom"
			}
			s.Rows = append(s.Rows, Setting{label, text})
		}
		if len(s.Rows) > 0 {
			sections = append(sections, s)
		}
	}
	section("General", m, "mode|Mode", "port|HTTP port", "socks-port|SOCKS port", "mixed-port|Mixed port", "allow-lan|Allow LAN", "ipv6|IPv6", "log-level|Log level", "unified-delay|Unified delay", "tcp-concurrent|Concurrent TCP", "find-process-mode|Process lookup")
	dns, _ := m["dns"].(doc)
	section("DNS", dns, "enable|Enabled", "enhanced-mode|Mode", "ipv6|IPv6", "nameserver|Nameservers", "default-nameserver|Default nameservers", "proxy-server-nameserver|Proxy nameservers", "fallback|Fallback", "fake-ip-range|Fake IP range", "fake-ip-range6|IPv6 range", "fake-ip-filter-mode|Filter mode", "respect-rules|Respect rules")
	tun, _ := m["tun"].(doc)
	section("TUN", tun, "enable|Enabled", "stack|Stack", "auto-route|Auto route", "strict-route|Strict route", "auto-detect-interface|Detect interface", "dns-hijack|DNS hijack")
	sniffer, _ := m["sniffer"].(doc)
	section("Sniffer", sniffer, "enable|Enabled", "force-dns-mapping|Force DNS mapping", "parse-pure-ip|Parse IP addresses", "override-destination|Override destination")
	counts := doc{}
	for _, key := range []string{"proxies", "proxy-groups", "proxy-providers", "rules", "rule-providers"} {
		rows, _ := m[key].([]any)
		named, _ := m[key].(doc)
		counts[key] = len(rows) + len(named)
	}
	section("Routing", counts, "proxies|Static nodes", "proxy-groups|Proxy groups", "proxy-providers|Proxy providers", "rules|Rules", "rule-providers|Rule providers")
	return sections, nil
}
