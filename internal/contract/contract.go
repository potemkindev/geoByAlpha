// Package contract contains the types shared by both GeoNames search engines.
package contract

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"unicode"
	"unicode/utf8"

	"geo-by-alpha/internal/namekey"
)

var ErrInvalidRequest = errors.New("invalid request")
var ErrNotFound = errors.New("place not found")

type Metadata struct {
	SchemaVersion   int               `json:"schema_version"`
	BuiltAt         string            `json:"built_at"`
	Source          string            `json:"source"`
	SourceURL       string            `json:"source_url"`
	License         string            `json:"license"`
	LicenseURL      string            `json:"license_url"`
	Sources         map[string]string `json:"sources"`
	PlaceCount      int               `json:"place_count"`
	SearchNameCount int               `json:"search_name_count"`
	Excluded        map[string]int    `json:"excluded"`
	Engine          string            `json:"engine,omitempty"`
	FormatVersion   int               `json:"format_version,omitempty"`
	SnapshotID      string            `json:"snapshot_id,omitempty"`
}

func (m Metadata) Clone() Metadata {
	m.Sources = maps.Clone(m.Sources)
	m.Excluded = maps.Clone(m.Excluded)
	return m
}

type Options struct {
	HomeCountry                           string
	CISCountryCodes                       []string
	DefaultLimit, MaxLimit, MaxQueryChars int
}

func DefaultOptions() Options {
	return Options{
		HomeCountry:     "RU",
		CISCountryCodes: []string{"AM", "AZ", "BY", "KZ", "KG", "MD", "TJ", "TM", "UZ"},
		DefaultLimit:    10,
		MaxLimit:        50,
		MaxQueryChars:   80,
	}
}

func ValidateOptions(opts Options) error {
	if !ValidCountry(opts.HomeCountry) || opts.DefaultLimit < 1 || opts.MaxLimit < opts.DefaultLimit || opts.MaxQueryChars < 2 {
		return fmt.Errorf("%w: invalid options", ErrInvalidRequest)
	}
	for _, c := range opts.CISCountryCodes {
		if !ValidCountry(c) {
			return fmt.Errorf("%w: invalid country", ErrInvalidRequest)
		}
	}
	return nil
}

type Place struct {
	GeonameID   int64   `json:"geoname_id"`
	Name        string  `json:"name"`
	MatchedName string  `json:"matched_name,omitempty"`
	CountryCode string  `json:"country_code"`
	CountryName string  `json:"country_name"`
	RegionCode  *string `json:"region_code"`
	RegionName  *string `json:"region_name"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	Timezone    *string `json:"timezone"`
	Population  int64   `json:"population"`
	FeatureCode string  `json:"feature_code"`
}

type SearchRequest struct {
	Query, Language, Country string
	Limit                    int
}

func ValidCountry(code string) bool {
	return len(code) == 2 && code[0] >= 'A' && code[0] <= 'Z' && code[1] >= 'A' && code[1] <= 'Z'
}

func ValidLanguage(lang string) bool { return lang == "" || lang == "ru" || lang == "en" }

func PrepareSearch(opts Options, req SearchRequest) (query string, count int, lang string, limit int, err error) {
	return prepareSearch(opts, req, false)
}

// PrepareWordSearch validates a query after converting hyphens to word boundaries.
func PrepareWordSearch(opts Options, req SearchRequest) (query string, count int, lang string, limit int, err error) {
	return prepareSearch(opts, req, true)
}

func prepareSearch(opts Options, req SearchRequest, wordPrefix bool) (query string, count int, lang string, limit int, err error) {
	if !utf8.ValidString(req.Query) || strings.ContainsRune(req.Query, 0) {
		return "", 0, "", 0, fmt.Errorf("%w: invalid query encoding", ErrInvalidRequest)
	}
	query = namekey.Normalize(req.Query)
	if wordPrefix {
		query = namekey.WordKey(query)
	}
	count = utf8.RuneCountInString(query)
	if count < 2 || count > opts.MaxQueryChars || !ValidLanguage(req.Language) ||
		(req.Country != "" && !ValidCountry(req.Country)) || req.Limit < 0 || req.Limit > opts.MaxLimit {
		return "", 0, "", 0, fmt.Errorf("%w: query, language, country or limit", ErrInvalidRequest)
	}
	limit = req.Limit
	if limit == 0 {
		limit = opts.DefaultLimit
	}
	lang = req.Language
	if lang == "" {
		lang = "en"
		for _, r := range query {
			if unicode.IsLetter(r) {
				if unicode.In(r, unicode.Cyrillic) {
					lang = "ru"
				}
				break
			}
		}
	}
	return query, count, lang, limit, nil
}
