package mobile

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func TestFilterAppLinks(t *testing.T) {
	links := []string{
		"vless://11111111-2222-3333-4444-555555555555@example.com:443?security=tls#vless",
		"wireguard://cHJpdmF0ZS1rZXktcHJpdmF0ZS1rZXktcHJpdmF0ZS0y@1.2.3.4:2408?publickey=cHVibGljLWtleS1wdWJsaWMta2V5LXB1YmxpYy1rZXky&address=172.16.0.2#wg",
		"  WG://something",
		"hysteria2://secret@example.com:443?sni=example.com#hy2",
		"HY2://secret@example.com:443",
		"trojan://secret@example.com:443?security=tls#trojan",
		"socks5://127.0.0.1:1080#socks",
		"vmess://eyJ2IjoiMiJ9",
		"ss://YWVzLTI1Ni1nY206c2VjcmV0@127.0.0.1:8388#ss",
		"https://example.com/sub.txt",
	}
	got := filterAppLinks(links)
	want := []string{
		"vless://11111111-2222-3333-4444-555555555555@example.com:443?security=tls#vless",
		"trojan://secret@example.com:443?security=tls#trojan",
		"socks5://127.0.0.1:1080#socks",
		"vmess://eyJ2IjoiMiJ9",
		"ss://YWVzLTI1Ni1nY206c2VjcmV0@127.0.0.1:8388#ss",
		"https://example.com/sub.txt",
	}
	if len(got) != len(want) {
		t.Fatalf("filterAppLinks returned %d links, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("link %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// Preview must not list WireGuard or Hysteria2 among the selectable types, and
// Start must never see them, even when they come from the user's own links.
func TestPreviewExcludesWireGuardAndHysteria2(t *testing.T) {
	config := `{
		"rawLinks": [
			"vless://11111111-2222-3333-4444-555555555555@example.com:443?security=tls#vless",
			"wireguard://cHJpdmF0ZS1rZXktcHJpdmF0ZS1rZXktcHJpdmF0ZS0y@1.2.3.4:2408?publickey=cHVibGljLWtleS1wdWJsaWMta2V5LXB1YmxpYy1rZXky&address=172.16.0.2#wg",
			"hysteria2://secret@example.com:443?sni=example.com#hy2",
			"hy2://secret@example.org:443#hy2b"
		],
		"targetUrl": "https://cp.cloudflare.com/generate_204",
		"dataDir": ` + strconv.Quote(t.TempDir()) + `
	}`
	session, err := NewSession(config)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer session.Close()
	raw, err := session.Preview()
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	var preview struct {
		TotalLinks int `json:"totalLinks"`
		Types      []struct {
			Type  string `json:"type"`
			Count int    `json:"count"`
		} `json:"types"`
	}
	if err := json.Unmarshal([]byte(raw), &preview); err != nil {
		t.Fatalf("invalid preview JSON %q: %v", raw, err)
	}
	if preview.TotalLinks != 1 {
		t.Errorf("totalLinks = %d, want 1 (hidden links must be filtered): %s", preview.TotalLinks, raw)
	}
	if len(preview.Types) != 1 || preview.Types[0].Type != "vless" || preview.Types[0].Count != 1 {
		t.Errorf("types = %+v, want only vless x1", preview.Types)
	}
	if strings.Contains(raw, "wireguard") || strings.Contains(raw, "hysteria2") {
		t.Errorf("preview JSON must not mention hidden types: %s", raw)
	}
}
