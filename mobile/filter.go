package mobile

import "strings"

// appExcludedSchemes lists the share-link schemes the Android app hides and
// never tests. WireGuard and Hysteria2 nodes from public subscriptions crashed
// the mobile core while scanning, so the app ignores them completely; the CLI
// still supports both.
var appExcludedSchemes = []string{"wireguard://", "wg://", "hysteria2://", "hy2://"}

// filterAppLinks drops hidden link types so they are neither counted in
// Preview nor parsed and tested in Start.
func filterAppLinks(rawLinks []string) []string {
	filtered := make([]string, 0, len(rawLinks))
	for _, raw := range rawLinks {
		if isAppExcludedLink(raw) {
			continue
		}
		filtered = append(filtered, raw)
	}
	return filtered
}

func isAppExcludedLink(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	for _, scheme := range appExcludedSchemes {
		if strings.HasPrefix(lower, scheme) {
			return true
		}
	}
	return false
}
