package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConfigDefaultsAndExplicitEmptyCIS(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte("[index]\npath = 'data/test.sqlite'\n[ranking]\ncis_country_codes = []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:8080" || c.DefaultLimit != 10 || c.MaxLimit != 50 || c.MaxQueryChars != 80 || c.QueryTimeout != 200*time.Millisecond || c.CISCountryCodes == nil || len(c.CISCountryCodes) != 0 || c.IndexPath != filepath.Join(filepath.Dir(p), "data/test.sqlite") {
		t.Fatalf("config: %+v", c)
	}
}
func TestConfigRejectsUnknownAndInvalid(t *testing.T) {
	for _, data := range []string{"unknown=1", "[search]\nmax_limit=0", "[http]\nquery_timeout='bad'", "[http]\nquery_timeout='999999999999999999999h'", "[http]\nquery_timeout='0s'", "[index]\nunknown=1"} {
		p := filepath.Join(t.TempDir(), "config.toml")
		os.WriteFile(p, []byte(data), 0600)
		if _, err := LoadConfig(p); err == nil {
			t.Fatalf("accepted %q", data)
		}
	}
}

func TestConfigExplicitOverrides(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	data := "[http]\nlisten='0.0.0.0:9000'\nquery_timeout='1.5s'\n[index]\npath='/tmp/catalog.sqlite'\n[search]\ndefault_limit=3\nmax_limit=8\nmax_query_chars=30\n[ranking]\nhome_country='US'\ncis_country_codes=['CA']\n"
	if err := os.WriteFile(p, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "0.0.0.0:9000" || c.QueryTimeout != 1500*time.Millisecond || c.IndexPath != "/tmp/catalog.sqlite" || c.DefaultLimit != 3 || c.MaxLimit != 8 || c.MaxQueryChars != 30 || c.HomeCountry != "US" || len(c.CISCountryCodes) != 1 || c.CISCountryCodes[0] != "CA" {
		t.Fatalf("config: %+v", c)
	}
}
