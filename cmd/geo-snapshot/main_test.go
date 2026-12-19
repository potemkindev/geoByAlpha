package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geo-by-alpha/internal/contract"
	"geo-by-alpha/internal/packedformat"
	_ "modernc.org/sqlite"
)

func TestExportDeterministicUnicodeAndSparseIDs(t *testing.T) {
	dir := t.TempDir()
	dbpath := filepath.Join(dir, "fixture.sqlite")
	db, err := sql.Open("sqlite", dbpath)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`PRAGMA user_version=1`,
		`CREATE TABLE metadata(key TEXT PRIMARY KEY,value TEXT NOT NULL)`,
		`CREATE TABLE countries(code TEXT PRIMARY KEY,name_default TEXT,name_ru TEXT,name_en TEXT)`,
		`CREATE TABLE regions(code TEXT PRIMARY KEY,country_code TEXT,name_default TEXT,name_ru TEXT,name_en TEXT)`,
		`CREATE TABLE places(geoname_id INTEGER PRIMARY KEY,country_code TEXT,region_code TEXT,name_default TEXT,name_ru TEXT,name_en TEXT,population INTEGER,latitude REAL,longitude REAL,timezone TEXT,feature_code TEXT)`,
		`CREATE TABLE place_names(name_id INTEGER PRIMARY KEY,geoname_id INTEGER,name TEXT,normalized TEXT)`,
		`CREATE TABLE place_short_matches(query_key TEXT,country_code TEXT,population INTEGER,quality INTEGER,geoname_id INTEGER,name_id INTEGER)`,
		`INSERT INTO metadata VALUES('catalog','{"schema_version":1,"sources":{"b":"22","a":"11"},"place_count":2,"search_name_count":2}')`,
		`INSERT INTO countries VALUES('RU','Russia',NULL,'Russia')`,
		`INSERT INTO regions VALUES('RU.01','RU','Region',NULL,NULL)`,
		`INSERT INTO places VALUES(20,'RU',NULL,'Second',NULL,NULL,3,1,2,NULL,'PPL'),(10,'RU','RU.01','First',NULL,NULL,10,3,4,'UTC','PPL')`,
		`INSERT INTO place_names VALUES(9,20,'Москва','москва'),(3,10,'Мама','мама')`,
		`INSERT INTO place_short_matches VALUES('ма','RU',3,2,20,9),('ма','RU',10,1,10,3)`,
	}
	for _, q := range statements {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(dbpath)
	if err != nil {
		t.Fatal(err)
	}
	if err := export(dbpath, dbpath); err == nil {
		t.Fatal("expected source-as-output error")
	}
	after, err := os.ReadFile(dbpath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("source changed")
	}

	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err = export(dbpath, a); err != nil {
		t.Fatal(err)
	}
	if err = export(dbpath, b); err != nil {
		t.Fatal(err)
	}
	x, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := os.ReadFile(b)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(x)); got != "0d47c22f239d943d5a4a4e0047c3eeee10e28d99fb07ddeadb932e62b40fa793" {
		t.Fatalf("legacy output changed: %s", got)
	}
	if !bytes.Equal(x, y) {
		t.Fatal("exports differ")
	}
	word := filepath.Join(dir, "word")
	if err = exportMode(dbpath, word, "word-prefix"); err != nil {
		t.Fatal(err)
	}
	w, err := os.ReadFile(word)
	if err != nil {
		t.Fatal(err)
	}
	if got := binary.LittleEndian.Uint32(w[8:]); got != 2 {
		t.Fatalf("version %d", got)
	}
	wordSection := func(n int) []byte {
		off := binary.LittleEndian.Uint32(w[12+n*8:])
		size := binary.LittleEndian.Uint32(w[16+n*8:])
		return w[off : off+size]
	}
	var wm contract.Metadata
	if err = json.Unmarshal(wordSection(packedformat.MetadataSection), &wm); err != nil {
		t.Fatal(err)
	}
	if wm.Engine != "go-embedded-word-prefix" || wm.FormatVersion != 2 {
		t.Fatalf("metadata: %+v", wm)
	}
	suffix := wordSection(packedformat.WordSuffixesSection)
	if fmt.Sprint(suffix) != "[0 0 0 0 0 0 0 0 1 0 0 0 0 0 0 0]" {
		t.Fatalf("suffixes: %v", suffix)
	}
	if len(wordSection(packedformat.PostingsSection)) != 0 {
		t.Fatal("nonempty postings")
	}
	section := func(n int) []byte {
		off := binary.LittleEndian.Uint32(x[12+n*8:])
		size := binary.LittleEndian.Uint32(x[16+n*8:])
		return x[off : off+size]
	}
	var m contract.Metadata
	if err = json.Unmarshal(section(packedformat.MetadataSection), &m); err != nil {
		t.Fatal(err)
	}
	if m.Engine != "go-embedded" || m.FormatVersion != 1 || m.SnapshotID != "8d6be472c8298e2437303c249c6bd0f768d986f1e3f91ff57cd7e610c5a360e1" {
		t.Fatalf("metadata: %+v", m)
	}
	aliases := section(packedformat.AliasesSection)
	if len(aliases) != 24 || binary.LittleEndian.Uint32(aliases) != 0 || binary.LittleEndian.Uint32(aliases[12:]) != 1 {
		t.Fatalf("aliases %v", aliases)
	}
	tri := section(packedformat.TrigramsSection)
	posts := section(packedformat.PostingsSection)
	found := false
	for i := 0; i < len(tri); i += 20 {
		r := tri[i : i+20]
		if binary.LittleEndian.Uint32(r) == uint32('м') && binary.LittleEndian.Uint32(r[4:]) == uint32('а') && binary.LittleEndian.Uint32(r[8:]) == uint32('м') {
			start := binary.LittleEndian.Uint32(r[12:])
			count := binary.LittleEndian.Uint32(r[16:])
			if count != 1 || binary.LittleEndian.Uint32(posts[start*4:]) != 0 {
				t.Fatalf("bad postings %d %d", start, count)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("Cyrillic trigram missing")
	}
	matches := section(packedformat.MatchesSection)
	if len(matches) != 16 || binary.LittleEndian.Uint32(matches) != 0 || binary.LittleEndian.Uint32(matches[8:]) != 1 {
		t.Fatalf("matches %v", matches)
	}
}

func TestWordIndexBoundariesBestAliasAndWideKeys(t *testing.T) {
	aliases := []wordAlias{{0, "Zed York", "zed york"}, {0, "A York", "a york"}, {1, "York", "york"}, {2, "Йошкар-Ола", "йошкар ола"}}
	places := []wordPlace{{10, 5}, {20, 5}, {30, 1}}
	for i := 0; i < 1200; i++ {
		aliases = append(aliases, wordAlias{uint32(len(places)), "New York", "new york"})
		places = append(places, wordPlace{int64(i + 100), 2})
	}
	b := builder{strings: map[string]uint32{}}
	b.u32(packedformat.TextSection, 0)
	if err := buildWordIndex(&b, aliases, places); err != nil {
		t.Fatal(err)
	}
	text := b.sections[packedformat.TextSection].Bytes()
	str := func(ref uint32) string {
		n := binary.LittleEndian.Uint32(text[ref:])
		return string(text[ref+4 : ref+4+n])
	}
	keys := b.sections[packedformat.KeysSection].Bytes()
	matches := b.sections[packedformat.MatchesSection].Bytes()
	found := map[string]bool{}
	for i := 0; i < len(keys); i += packedformat.KeySize {
		k := str(binary.LittleEndian.Uint32(keys[i:]))
		start := binary.LittleEndian.Uint32(keys[i+4:])
		count := binary.LittleEndian.Uint32(keys[i+8:])
		found[k] = true
		if k == "yo" {
			if count != 1202 {
				t.Fatalf("yo count = %d", count)
			}
			first := matches[start*8:]
			if binary.LittleEndian.Uint32(first) != 2 || binary.LittleEndian.Uint32(first[4:]) != 1 {
				t.Fatalf("yo first %v", first[:8])
			}
			second := first[8:]
			if binary.LittleEndian.Uint32(second) != 1 || binary.LittleEndian.Uint32(second[4:]) != 2 {
				t.Fatalf("yo best alias %v", second[:8])
			}
		}
	}
	if !found["yor"] {
		t.Fatal("wide key missing")
	}
	if found["ола"] {
		t.Fatal("narrow three-character key materialized")
	}
	if !found["ол"] {
		t.Fatal("Cyrillic word boundary missing")
	}
	suffixes := b.sections[packedformat.WordSuffixesSection].Bytes()
	last := ""
	var lastID uint32
	for i := 0; i < len(suffixes); i += 8 {
		id := binary.LittleEndian.Uint32(suffixes[i:])
		off := binary.LittleEndian.Uint32(suffixes[i+4:])
		suffix := aliases[id].normalized[off:]
		if i > 0 && (strings.Compare(last, suffix) > 0 || last == suffix && lastID > id) {
			t.Fatalf("unsorted suffix %q", suffix)
		}
		last, lastID = suffix, id
	}
}
