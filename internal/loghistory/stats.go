package loghistory

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Frequency struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

type Stats struct {
	Levels                            map[string]int `json:"levels"`
	Failures                          int            `json:"connection_failures"`
	Timeouts                          int            `json:"timeouts"`
	DNS                               int            `json:"dns_failures"`
	Anomalies                         int            `json:"anomalies"`
	Errors                            []Frequency    `json:"top_errors"`
	Domains                           []Frequency    `json:"top_domains"`
	Nodes                             []Frequency    `json:"top_nodes"`
	Periods                           []Frequency    `json:"peak_minutes"`
	Limited                           bool           `json:"ranking_limited"`
	messages, domains, nodes, minutes map[string]int
}

func newStats() *Stats {
	return &Stats{
		Levels:   map[string]int{"debug": 0, "info": 0, "warn": 0, "error": 0},
		messages: map[string]int{}, domains: map[string]int{},
		nodes: map[string]int{}, minutes: map[string]int{},
	}
}

// Bound cardinality even if every connection has a unique destination.
// Misra-Gries keeps frequent late arrivals visible. Counts are lower bounds
// when any table has filled up.
func (s *Stats) increment(table map[string]int, key string) {
	if key == "" {
		return
	}
	if len(key) > 256 {
		key = strings.ToValidUTF8(key[:256], "")
	}
	if table[key] != 0 {
		table[key]++
		return
	}
	if len(table) < 2048 {
		table[strings.Clone(key)] = 1
		return
	}
	s.Limited = true
	for k, n := range table {
		if n == 1 {
			delete(table, k)
		} else {
			table[k] = n - 1
		}
	}
}

var (
	domain = regexp.MustCompile(`(?i)\b(?:[a-z0-9_-]+\.)+[a-z]{2,63}\b`)
	node   = regexp.MustCompile(`(?i)\b(?:using|via|dial (?:tcp|udp)|node[=:]?)\s+([^\[\]()\s]+)(?:\[([^\]]+)\])?`)
)

func (s *Stats) add(r Record) {
	s.Levels[r.Level]++
	msg := strings.ToLower(r.Message)
	timeout := strings.Contains(msg, "timeout") || strings.Contains(msg, "timed out") || strings.Contains(msg, "deadline exceeded")
	failure := strings.Contains(msg, "refused") || strings.Contains(msg, "unreachable") || strings.Contains(msg, "reset by peer") || strings.Contains(msg, "failed") || strings.Contains(msg, "failure") || strings.Contains(msg, "no such host") || strings.Contains(msg, "error:") || strings.Contains(msg, "network is down")
	dns := strings.Contains(msg, "dns ") || strings.Contains(msg, "[dns]") || strings.Contains(msg, "lookup ") || strings.Contains(msg, "resolve ") || strings.Contains(msg, "no such host")
	connection := strings.Contains(msg, "dial ") || strings.Contains(msg, "connect ") || strings.Contains(msg, "connection ") || strings.Contains(msg, "[tcp]") || strings.Contains(msg, "[udp]") || strings.Contains(msg, "reset by peer")
	severe := r.Level == "error" || r.Level == "warn"
	if !severe && !timeout && !failure {
		return
	}
	s.Anomalies++
	if timeout {
		s.Timeouts++
	}
	if dns && (timeout || failure || severe) {
		s.DNS++
	}
	if connection && (timeout || failure) {
		s.Failures++
	}
	s.increment(s.minutes, time.UnixMilli(r.Time).Format("2006-01-02 15:04 -07:00"))
	s.increment(s.domains, domain.FindString(msg))
	if r.Source == "supervisor" && strings.HasPrefix(r.Message, "Delay Probe ") {
		_, name, _ := strings.Cut(r.Message, " using ")
		s.increment(s.nodes, name)
	} else if match := node.FindStringSubmatch(r.Message); match != nil {
		name := cmp.Or(match[2], match[1])
		if !strings.Contains(name, ":") {
			s.increment(s.nodes, name)
		}
	}
	// Mihomo prefixes errors with the source socket and routing decision.
	reason := r.Message
	if _, tail, ok := strings.Cut(reason, " error: "); ok {
		reason = tail
	}
	s.increment(s.messages, reason)
}

func top(table map[string]int) []Frequency {
	rows := make([]Frequency, 0, len(table))
	for key, n := range table {
		rows = append(rows, Frequency{key, n})
	}
	slices.SortFunc(rows, func(a, b Frequency) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Value, b.Value))
	})
	return rows[:min(10, len(rows))]
}

func (s *Stats) finish() {
	s.Errors = top(s.messages)
	s.Domains = top(s.domains)
	s.Nodes = top(s.nodes)
	s.Periods = top(s.minutes)
}
