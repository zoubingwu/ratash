package service

// Match the Core's preference for the IPv4 default, with an IPv6 fallback.
// A lookup for a probe IP would follow the very TUN routes we must avoid.
type trialRoute struct {
	name   string
	ipv6   bool
	metric uint64
}

func (r *trialRoute) consider(name string, ipv6 bool, metric uint64) {
	if name != "" && (r.name == "" || r.ipv6 && !ipv6 || r.ipv6 == ipv6 && metric < r.metric) {
		*r = trialRoute{name, ipv6, metric}
	}
}
