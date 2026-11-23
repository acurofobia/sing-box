package libbox

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/sagernet/sing-box/common/srs"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

func TestBinaryRuleSetContainsIPCIDR(t *testing.T) {
	for _, tc := range []struct {
		name, rule string
		want       bool
	}{
		{"office-prefixes", `{"type":"logical","mode":"or","rules":[{"domain":"example.org"},{"ip_cidr":"192.0.2.0/24"}]}`, true},
		{"geoip-site", `{"domain":"example.org"}`, false},
		{"source-addresses", `{"source_ip_cidr":"192.0.2.0/24"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var rules option.PlainRuleSet
			if err := json.Unmarshal([]byte(`{"rules":[`+tc.rule+`]}`), &rules); err != nil {
				t.Fatal(err)
			}
			var data bytes.Buffer
			if err := srs.Write(&data, rules, C.RuleSetVersionCurrent); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), tc.name+".srs")
			if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := BinaryRuleSetContainsIPCIDR(path)
			if err != nil || got != tc.want {
				t.Fatalf("got %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestProbeOutboundsDirectDefault(t *testing.T) {
	config := `{"outbounds":[{"type":"direct","tag":"direct"},{"type":"socks","tag":"proxy","server":"127.0.0.1","server_port":9}],"route":{"final":"direct"}}`
	result, err := ProbeOutbounds(config)
	if err != nil {
		t.Fatal(err)
	}
	var metadata struct {
		Default       string   `json:"default"`
		DefaultUsable bool     `json:"defaultUsable"`
		Candidates    []string `json:"candidates"`
	}
	if err := json.Unmarshal([]byte(result), &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata.Default != "direct" || metadata.DefaultUsable || len(metadata.Candidates) != 1 || metadata.Candidates[0] != "proxy" {
		t.Fatalf("unexpected probe metadata: %+v", metadata)
	}
}

func TestProbeOutboundsProxyDefault(t *testing.T) {
	config := `{"outbounds":[{"type":"socks","tag":"proxy","server":"127.0.0.1","server_port":9}]}`
	result, err := ProbeOutbounds(config)
	if err != nil {
		t.Fatal(err)
	}
	var metadata struct {
		DefaultUsable bool `json:"defaultUsable"`
	}
	if err := json.Unmarshal([]byte(result), &metadata); err != nil {
		t.Fatal(err)
	}
	if !metadata.DefaultUsable {
		t.Fatal("proxy default must be usable")
	}
}

func TestProbeConfigUnavailableProxy(t *testing.T) {
	config := `{"outbounds":[{"type":"socks","tag":"proxy","server":"127.0.0.1","server_port":9}]}`
	works, err := ProbeConfig(config, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if works {
		t.Fatal("unavailable proxy must fail both HTTPS checks")
	}
}

func TestProbeConfigRejectsDirect(t *testing.T) {
	config := `{"outbounds":[{"type":"direct","tag":"direct"}]}`
	works, err := ProbeConfig(config, "", 1000)
	if err == nil || works {
		t.Fatalf("direct outbound must require explicit selection: works=%v error=%v", works, err)
	}
}
