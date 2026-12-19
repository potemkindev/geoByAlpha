package service

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"geo-by-alpha/internal/contract"
	"github.com/BurntSushi/toml"
)

type Config struct {
	IndexPath       string
	Listen          string
	QueryTimeout    time.Duration
	HomeCountry     string
	CISCountryCodes []string
	DefaultLimit    int
	MaxLimit        int
	MaxQueryChars   int
}
type fileConfig struct {
	HTTP struct {
		Listen       string `toml:"listen"`
		QueryTimeout string `toml:"query_timeout"`
	} `toml:"http"`
	Index struct {
		Path string `toml:"path"`
	} `toml:"index"`
	Search struct {
		DefaultLimit  int `toml:"default_limit"`
		MaxLimit      int `toml:"max_limit"`
		MaxQueryChars int `toml:"max_query_chars"`
	} `toml:"search"`
	Ranking struct {
		HomeCountry     string   `toml:"home_country"`
		CISCountryCodes []string `toml:"cis_country_codes"`
	} `toml:"ranking"`
}

func DefaultConfig() Config {
	o := contract.DefaultOptions()
	return Config{IndexPath: "data/geo.sqlite", Listen: "127.0.0.1:8080", QueryTimeout: 200 * time.Millisecond, HomeCountry: o.HomeCountry, CISCountryCodes: o.CISCountryCodes, DefaultLimit: o.DefaultLimit, MaxLimit: o.MaxLimit, MaxQueryChars: o.MaxQueryChars}
}

// LoadConfig resolves a relative index path relative to the config file's directory.
func LoadConfig(path string) (Config, error) {
	c := DefaultConfig()
	if path != "" {
		var f fileConfig
		f.HTTP.Listen = c.Listen
		f.HTTP.QueryTimeout = c.QueryTimeout.String()
		f.Index.Path = c.IndexPath
		f.Search.DefaultLimit = c.DefaultLimit
		f.Search.MaxLimit = c.MaxLimit
		f.Search.MaxQueryChars = c.MaxQueryChars
		f.Ranking.HomeCountry = c.HomeCountry
		f.Ranking.CISCountryCodes = c.CISCountryCodes
		md, err := toml.DecodeFile(path, &f)
		if err != nil {
			return Config{}, err
		}
		if u := md.Undecoded(); len(u) > 0 {
			return Config{}, fmt.Errorf("unknown configuration fields: %v", u)
		}
		duration, err := time.ParseDuration(f.HTTP.QueryTimeout)
		if err != nil {
			return Config{}, fmt.Errorf("invalid http.query_timeout: %w", err)
		}
		c = Config{IndexPath: f.Index.Path, Listen: f.HTTP.Listen, QueryTimeout: duration, HomeCountry: f.Ranking.HomeCountry, CISCountryCodes: f.Ranking.CISCountryCodes, DefaultLimit: f.Search.DefaultLimit, MaxLimit: f.Search.MaxLimit, MaxQueryChars: f.Search.MaxQueryChars}
	}
	if strings.TrimSpace(c.IndexPath) == "" || strings.TrimSpace(c.Listen) == "" || c.QueryTimeout <= 0 || c.DefaultLimit <= 0 || c.MaxLimit <= 0 || c.DefaultLimit > c.MaxLimit || c.MaxQueryChars < 2 {
		return Config{}, fmt.Errorf("invalid configuration")
	}
	if path != "" && !filepath.IsAbs(c.IndexPath) {
		c.IndexPath = filepath.Join(filepath.Dir(path), c.IndexPath)
	}
	return c, nil
}
func (c Config) Options() contract.Options {
	return contract.Options{HomeCountry: c.HomeCountry, CISCountryCodes: c.CISCountryCodes, DefaultLimit: c.DefaultLimit, MaxLimit: c.MaxLimit, MaxQueryChars: c.MaxQueryChars}
}
