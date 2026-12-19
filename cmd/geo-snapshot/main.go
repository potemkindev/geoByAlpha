// geo-snapshot converts a schema-1 SQLite catalog to the embedded snapshot format.
package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"unicode/utf8"

	"geo-by-alpha/internal/contract"
	"geo-by-alpha/internal/namekey"
	f "geo-by-alpha/internal/packedformat"
	_ "modernc.org/sqlite"
)

func main() {
	input := flag.String("sqlite", "", "source SQLite catalog")
	output := flag.String("output", "", "output snapshot")
	mode := flag.String("mode", "", "snapshot mode (word-prefix)")
	flag.Parse()
	if *input == "" || *output == "" || flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: geo-snapshot --sqlite PATH --output PATH")
		os.Exit(2)
	}
	if err := exportMode(*input, *output, *mode); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type builder struct {
	sections [f.SectionCount]bytes.Buffer
	strings  map[string]uint32
	err      error
}

func (b *builder) u32(s int, v uint32) {
	if b.err == nil {
		b.err = binary.Write(&b.sections[s], binary.LittleEndian, v)
	}
}
func (b *builder) u64(s int, v uint64) {
	if b.err == nil {
		b.err = binary.Write(&b.sections[s], binary.LittleEndian, v)
	}
}
func (b *builder) ref(s string) uint32 {
	if s == "" {
		return 0
	}
	if p, ok := b.strings[s]; ok {
		return p
	}
	if !utf8.ValidString(s) || uint64(b.sections[f.TextSection].Len())+4+uint64(len(s)) > math.MaxUint32 {
		b.err = errors.New("invalid or oversized string table")
		return 0
	}
	p := uint32(b.sections[f.TextSection].Len())
	b.u32(f.TextSection, uint32(len(s)))
	b.sections[f.TextSection].WriteString(s)
	b.strings[s] = p
	return p
}
func (b *builder) refs(section int, values ...string) {
	for _, v := range values {
		b.u32(section, b.ref(v))
	}
}
func ordinal(n int) (uint32, error) {
	if uint64(n) > math.MaxUint32 {
		return 0, errors.New("too many records")
	}
	return uint32(n), nil
}

type trigram [3]rune

func export(input, output string) (err error) {
	return exportMode(input, output, "")
}

func exportMode(input, output, mode string) (err error) {
	if mode != "" && mode != "word-prefix" {
		return fmt.Errorf("unknown mode %q", mode)
	}
	sourceInfo, err := os.Stat(input)
	if err != nil {
		return err
	}
	outputInfo, err := os.Stat(output)
	if err == nil && os.SameFile(sourceInfo, outputInfo) {
		return errors.New("output must differ from source database")
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	abs, err := filepath.Abs(input)
	if err != nil {
		return err
	}
	uri := (&url.URL{Scheme: "file", Path: abs, RawQuery: "mode=ro"}).String()
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err = tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version != 1 {
		return fmt.Errorf("unsupported SQLite schema version %d", version)
	}
	var raw string
	if err = tx.QueryRow("SELECT value FROM metadata WHERE key='catalog'").Scan(&raw); err != nil {
		return err
	}
	var meta contract.Metadata
	if err = json.Unmarshal([]byte(raw), &meta); err != nil {
		return err
	}
	if meta.SchemaVersion != 1 {
		return fmt.Errorf("unsupported metadata schema version %d", meta.SchemaVersion)
	}
	names := make([]string, 0, len(meta.Sources))
	for n := range meta.Sources {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		fmt.Fprintf(h, "%s\x00%s\n", n, meta.Sources[n])
	}
	meta.Engine = "go-embedded"
	meta.FormatVersion = 1
	if mode == "word-prefix" {
		meta.Engine = "go-embedded-word-prefix"
		meta.FormatVersion = f.WordPrefixVersion
	}
	meta.SnapshotID = hex.EncodeToString(h.Sum(nil))
	b := builder{strings: make(map[string]uint32)}
	m, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	b.sections[f.MetadataSection].Write(m)
	b.u32(f.TextSection, 0)
	countries, regions := map[string]uint32{}, map[string]uint32{}
	divisions := func(query string, target map[string]uint32) error {
		rows, e := tx.Query(query)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var code, def, ru, en string
			if e = rows.Scan(&code, &def, &ru, &en); e != nil {
				return e
			}
			idx, e := ordinal(b.sections[f.DivisionsSection].Len()/f.DivisionSize + 1)
			if e != nil {
				return e
			}
			target[code] = idx
			b.refs(f.DivisionsSection, code, def, ru, en)
		}
		return rows.Err()
	}
	if err = divisions(`SELECT code,name_default,COALESCE(name_ru,''),COALESCE(name_en,'') FROM countries ORDER BY code`, countries); err != nil {
		return err
	}
	if err = divisions(`SELECT code,name_default,COALESCE(name_ru,''),COALESCE(name_en,'') FROM regions ORDER BY code`, regions); err != nil {
		return err
	}
	places := map[int64]uint32{}
	var wordPlaces []wordPlace
	rows, err := tx.Query(`SELECT geoname_id,population,latitude,longitude,country_code,COALESCE(region_code,''),name_default,COALESCE(name_ru,''),COALESCE(name_en,''),COALESCE(timezone,''),feature_code FROM places ORDER BY geoname_id`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, pop int64
		var lat, lon float64
		var country, region, def, ru, en, tz, feature string
		if err = rows.Scan(&id, &pop, &lat, &lon, &country, &region, &def, &ru, &en, &tz, &feature); err != nil {
			rows.Close()
			return err
		}
		c, ok := countries[country]
		if !ok || id < 0 || pop < 0 {
			rows.Close()
			return fmt.Errorf("invalid place %d", id)
		}
		r := uint32(0)
		if region != "" {
			var found bool
			r, found = regions[region]
			if !found {
				rows.Close()
				return fmt.Errorf("unknown region %q", region)
			}
		}
		idx, e := ordinal(len(places))
		if e != nil {
			rows.Close()
			return e
		}
		places[id] = idx
		if mode == "word-prefix" {
			wordPlaces = append(wordPlaces, wordPlace{id, pop})
		}
		b.u64(f.PlacesSection, uint64(id))
		b.u64(f.PlacesSection, uint64(pop))
		b.u64(f.PlacesSection, math.Float64bits(lat))
		b.u64(f.PlacesSection, math.Float64bits(lon))
		b.u32(f.PlacesSection, c)
		b.u32(f.PlacesSection, r)
		b.refs(f.PlacesSection, def, ru, en, tz, feature)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	aliases := map[int64]uint32{}
	trigrams := map[trigram][]uint32{}
	var wordAliases []wordAlias
	rows, err = tx.Query(`SELECT name_id,geoname_id,name,normalized FROM place_names ORDER BY name_id`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, place int64
		var name, norm string
		if err = rows.Scan(&id, &place, &name, &norm); err != nil {
			rows.Close()
			return err
		}
		p, ok := places[place]
		if !ok {
			rows.Close()
			return fmt.Errorf("unknown place %d", place)
		}
		a, e := ordinal(len(aliases))
		if e != nil {
			rows.Close()
			return e
		}
		aliases[id] = a
		if mode == "word-prefix" {
			norm = namekey.WordKey(norm)
			wordAliases = append(wordAliases, wordAlias{p, name, norm})
		}
		b.u32(f.AliasesSection, p)
		b.refs(f.AliasesSection, name, norm)
		if mode == "word-prefix" {
			continue
		}
		r := []rune(norm)
		seen := map[trigram]bool{}
		for i := 0; i+2 < len(r); i++ {
			t := trigram{r[i], r[i+1], r[i+2]}
			if !seen[t] {
				trigrams[t] = append(trigrams[t], a)
				seen[t] = true
			}
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if mode == "word-prefix" {
		if err = buildWordIndex(&b, wordAliases, wordPlaces); err != nil {
			return err
		}
	} else {
		ts := make([]trigram, 0, len(trigrams))
		for t := range trigrams {
			ts = append(ts, t)
		}
		sort.Slice(ts, func(i, j int) bool {
			for k := 0; k < 3; k++ {
				if ts[i][k] != ts[j][k] {
					return ts[i][k] < ts[j][k]
				}
			}
			return false
		})
		for _, t := range ts {
			start, e := ordinal(b.sections[f.PostingsSection].Len() / 4)
			if e != nil {
				return e
			}
			count, e := ordinal(len(trigrams[t]))
			if e != nil {
				return e
			}
			for _, r := range t {
				b.u32(f.TrigramsSection, uint32(r))
			}
			b.u32(f.TrigramsSection, start)
			b.u32(f.TrigramsSection, count)
			for _, a := range trigrams[t] {
				b.u32(f.PostingsSection, a)
			}
		}
		rows, err = tx.Query(`SELECT query_key,name_id,quality FROM place_short_matches ORDER BY query_key COLLATE BINARY,population DESC,quality,geoname_id`)
		if err != nil {
			return err
		}
		var key string
		var start, count uint32
		first := true
		flush := func() {
			if !first {
				b.u32(f.KeysSection, b.ref(key))
				b.u32(f.KeysSection, start)
				b.u32(f.KeysSection, count)
			}
		}
		for rows.Next() {
			var k string
			var id, quality int64
			if err = rows.Scan(&k, &id, &quality); err != nil {
				rows.Close()
				return err
			}
			a, ok := aliases[id]
			if !ok || quality < 0 || quality > math.MaxUint32 {
				rows.Close()
				return fmt.Errorf("invalid match for alias %d", id)
			}
			if first || k != key {
				flush()
				key = k
				start, err = ordinal(b.sections[f.MatchesSection].Len() / f.MatchSize)
				if err != nil {
					rows.Close()
					return err
				}
				count = 0
				first = false
			}
			if count == math.MaxUint32 {
				rows.Close()
				return errors.New("too many matches")
			}
			count++
			b.u32(f.MatchesSection, a)
			b.u32(f.MatchesSection, uint32(quality))
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		flush()
	}
	if b.err != nil {
		return b.err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	var header bytes.Buffer
	header.WriteString(f.Magic)
	versionOut := uint32(f.Version)
	if mode == "word-prefix" {
		versionOut = f.WordPrefixVersion
	}
	binary.Write(&header, binary.LittleEndian, versionOut)
	offset := uint64(f.HeaderSize)
	for i := range b.sections {
		length := uint64(b.sections[i].Len())
		if offset+length > math.MaxUint32 {
			return errors.New("snapshot exceeds 4 GiB")
		}
		binary.Write(&header, binary.LittleEndian, uint32(offset))
		binary.Write(&header, binary.LittleEndian, uint32(length))
		offset += length
	}
	tmp, err := os.CreateTemp(filepath.Dir(output), ".geo-snapshot-*")
	if err != nil {
		return err
	}
	defer func() {
		tmp.Close()
		if err != nil {
			os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(header.Bytes()); err != nil {
		return err
	}
	for i := range b.sections {
		if _, err = tmp.Write(b.sections[i].Bytes()); err != nil {
			return err
		}
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), output)
}
