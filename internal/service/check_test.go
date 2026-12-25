package service

import (
	"bytes"
	"strings"
	"testing"

	"github.com/zoubingwu/ratash/internal/config"
	"go.yaml.in/yaml/v3"
)

func TestTrialKeepsRulesAndIsolatesListeners(t *testing.T) {
	ep := config.Endpoint{Path: controller(t.TempDir()), Secret: "live-secret"}
	cfg, err := config.Compile([]byte("port: 8080\nallow-lan: true\ndns: {listen: '0.0.0.0:53'}\nrules: [\"MATCH,DIRECT\"]\n"), nil, ep)
	if err != nil {
		t.Fatal(err)
	}
	live := append(bytes.Clone(cfg.YAML), []byte("mixed-port: 7890\nsocks-port: 1080\n")...)
	endpoint := config.Endpoint{Path: controller(t.TempDir()), Secret: "other"}
	if _, err := trialConfig(live, endpoint, 12345, "test", ""); err == nil {
		t.Fatal("accepted an unbound trial")
	}
	raw, err := trialConfig(live, endpoint, 12345, "test", "test uplink")
	if err != nil || bytes.Contains(raw, []byte(ep.Secret)) || bytes.Contains(raw, []byte("listen:")) || bytes.Contains(raw, []byte("-port:")) {
		t.Fatal("live settings in trial")
	}
	var trial struct {
		TUN                   struct{ Enable bool }
		Port                  int
		Rules, Authentication []string
		LAN                   bool   `yaml:"allow-lan"`
		Interface             string `yaml:"interface-name"`
	}
	if yaml.Unmarshal(raw, &trial) != nil || trial.Interface != "test uplink" || trial.TUN.Enable || trial.LAN || trial.Port != 12345 || len(trial.Authentication) != 1 || len(trial.Rules) != 1 || trial.Rules[0] != "MATCH,DIRECT" {
		t.Fatal("invalid trial")
	}
	if _, err := config.Verify(cfg.YAML, ep); err != nil {
		t.Fatal(err)
	}
}

func TestGeoPins(t *testing.T) {
	for _, pin := range bundled() {
		if pin.Name == "" || pin.Size <= 0 || pin.Size > maxGeo || !validDigest(pin.SHA) || !strings.HasPrefix(pin.URL, "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/") {
			t.Fatalf("invalid Geo pin for %s", pin.Name)
		}
	}
}
