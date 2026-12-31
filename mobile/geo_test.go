package mobile

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestFlagForCountry(t *testing.T) {
	cases := map[string]string{
		"DE": "🇩🇪",
		"IR": "🇮🇷",
		"US": "🇺🇸",
		"":   "",
		"X":  "",
		"12": "",
		"de": "",
	}
	for code, want := range cases {
		if got := flagForCountry(code); got != want {
			t.Errorf("flagForCountry(%q) = %q, want %q", code, got, want)
		}
	}
}

func TestGeoInfoIPWithoutDatabase(t *testing.T) {
	if err := InitGeo("", ""); err != nil {
		t.Fatalf("InitGeo: %v", err)
	}
	raw := GeoInfo("203.0.113.9")
	var result geoResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatalf("invalid JSON %q: %v", raw, err)
	}
	if result.IP != "203.0.113.9" || result.Error != "" {
		t.Errorf("unexpected result without a database: %+v", result)
	}
	if result.CountryCode != "" || result.Flag != "" {
		t.Errorf("country data must be empty without a database: %+v", result)
	}
	// A second call is served from the cache and must be identical.
	if again := GeoInfo("203.0.113.9"); again != raw {
		t.Errorf("cached response changed: %q vs %q", again, raw)
	}
}

func TestGeoInfoValidation(t *testing.T) {
	if raw := GeoInfo("  "); !strings.Contains(raw, `"error"`) {
		t.Errorf("blank host must return an error JSON, got %q", raw)
	}
}

func TestGeoInfoInvalidHost(t *testing.T) {
	InitGeo("", "")
	// An invalid hostname fails resolution locally without touching the network.
	raw := GeoInfo("bad host name with spaces")
	if !strings.Contains(raw, `"error"`) {
		t.Errorf("unresolvable host must return an error JSON, got %q", raw)
	}
}

// TestGeoLookupWithDatabase runs when a DB-IP country database is supplied:
// V2PINGO_TEST_GEOIP_V4=/path/to/dbip-country-ipv4.mmdb go test ./mobile/
func TestGeoLookupWithDatabase(t *testing.T) {
	path := os.Getenv("V2PINGO_TEST_GEOIP_V4")
	if path == "" {
		t.Skip("set V2PINGO_TEST_GEOIP_V4 to run the database lookup test")
	}
	if err := InitGeo(path, ""); err != nil {
		t.Fatalf("InitGeo: %v", err)
	}
	defer InitGeo("", "")
	result := lookupGeoInfo("8.8.8.8")
	if result.Error != "" || result.IP != "8.8.8.8" {
		t.Fatalf("unexpected lookup result: %+v", result)
	}
	if result.CountryCode == "" || result.Flag == "" {
		t.Fatalf("expected a country code and flag for 8.8.8.8, got %+v", result)
	}
	if got := GeoInfo("8.8.8.8"); !strings.Contains(got, `"countryCode":"`+result.CountryCode+`"`) {
		t.Errorf("GeoInfo JSON %q does not carry the looked-up country %q", got, result.CountryCode)
	}
}
