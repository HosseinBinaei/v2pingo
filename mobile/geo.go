package mobile

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/oschwald/maxminddb-golang"
)

// geoResult is what GeoInfo returns to the app: the resolved server IP (or
// the IP itself when host is already an address) and its country from the
// bundled offline GeoIP databases. The app localizes the country name and
// draws the flag from the ISO code.
type geoResult struct {
	IP          string `json:"ip"`
	CountryCode string `json:"countryCode"`
	Flag        string `json:"flag"`
	Error       string `json:"error,omitempty"`
}

var (
	geoMu    sync.Mutex
	geoV4    *maxminddb.Reader
	geoV6    *maxminddb.Reader
	geoCache = map[string]geoResult{}
)

// InitGeo opens the bundled IPv4 and IPv6 country databases. Either path may
// be empty, in which case lookups return only the resolved IP.
func InitGeo(v4Path, v6Path string) error {
	geoMu.Lock()
	defer geoMu.Unlock()
	if geoV4 != nil {
		_ = geoV4.Close()
		geoV4 = nil
	}
	if geoV6 != nil {
		_ = geoV6.Close()
		geoV6 = nil
	}
	geoCache = map[string]geoResult{}
	var firstErr error
	if v4Path != "" {
		reader, err := maxminddb.Open(v4Path)
		if err != nil {
			firstErr = fmt.Errorf("open ipv4 geo database: %w", err)
		} else {
			geoV4 = reader
		}
	}
	if v6Path != "" {
		reader, err := maxminddb.Open(v6Path)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("open ipv6 geo database: %w", err)
			}
		} else {
			geoV6 = reader
		}
	}
	return firstErr
}

// GeoInfo resolves host (a share link's server hostname or IP) and looks its
// country up in the bundled databases. It returns JSON:
// {"ip":"1.2.3.4","countryCode":"DE","flag":"🇩🇪"} or {"error":"..."}.
// Results are cached per host; resolution goes through the system resolver,
// which is outside the VPN because the app excludes itself from the tunnel.
func GeoInfo(host string) string {
	key := strings.ToLower(strings.TrimSpace(host))
	if key == "" {
		return `{"error":"host is required"}`
	}
	geoMu.Lock()
	cached, ok := geoCache[key]
	geoMu.Unlock()
	if ok {
		data, _ := json.Marshal(cached)
		return string(data)
	}
	result := lookupGeoInfo(key)
	if result.Error == "" {
		geoMu.Lock()
		geoCache[key] = result
		geoMu.Unlock()
	}
	data, err := json.Marshal(result)
	if err != nil {
		return `{"error":"encode geo info"}`
	}
	return string(data)
}

func lookupGeoInfo(host string) geoResult {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	addr, err := resolveHostAddr(ctx, host)
	if err != nil {
		return geoResult{Error: "could not resolve host"}
	}
	code := lookupCountry(addr)
	return geoResult{IP: addr.String(), CountryCode: code, Flag: flagForCountry(code)}
}

func resolveHostAddr(ctx context.Context, host string) (netip.Addr, error) {
	clean := strings.TrimSpace(host)
	clean = strings.Trim(clean, "[]")
	if zone := strings.LastIndex(clean, "%"); zone > 0 {
		clean = clean[:zone]
	}
	if addr, err := netip.ParseAddr(clean); err == nil {
		return addr.Unmap(), nil
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", clean)
	if err != nil {
		return netip.Addr{}, err
	}
	var firstV6 netip.Addr
	for _, addr := range addrs {
		addr = addr.Unmap()
		if addr.Is4() {
			return addr, nil
		}
		if !firstV6.IsValid() && addr.Is6() {
			firstV6 = addr
		}
	}
	if firstV6.IsValid() {
		return firstV6, nil
	}
	return netip.Addr{}, &net.AddrError{Err: "no address", Addr: host}
}

type geoRecord struct {
	CountryCode string `maxminddb:"country_code"`
	Country     struct {
		ISOCode string `maxminddb:"iso_code"`
	} `maxminddb:"country"`
}

func lookupCountry(addr netip.Addr) string {
	addr = addr.Unmap()
	if !addr.IsValid() {
		return ""
	}
	geoMu.Lock()
	v4, v6 := geoV4, geoV6
	geoMu.Unlock()
	ip := net.IP(addr.AsSlice())
	var record geoRecord
	var err error
	if addr.Is4() {
		if v4 == nil {
			return ""
		}
		err = v4.Lookup(ip, &record)
	} else {
		if v6 == nil {
			return ""
		}
		err = v6.Lookup(ip, &record)
	}
	if err != nil {
		return ""
	}
	code := strings.ToUpper(strings.TrimSpace(record.CountryCode))
	if code == "" {
		code = strings.ToUpper(strings.TrimSpace(record.Country.ISOCode))
	}
	return code
}

// flagForCountry turns an ISO 3166-1 alpha-2 code into its regional indicator
// emoji (for example "DE" -> 🇩🇪).
func flagForCountry(code string) string {
	if len(code) != 2 {
		return ""
	}
	first, second := code[0], code[1]
	if first < 'A' || first > 'Z' || second < 'A' || second > 'Z' {
		return ""
	}
	return string([]rune{
		0x1F1E6 + rune(first-'A'),
		0x1F1E6 + rune(second-'A'),
	})
}
