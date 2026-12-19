package embedded

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"geo-by-alpha/internal/packedformat"
)

// wordFixture is assembled independently of the snapshot writer.
func wordFixture() string {
	sections := make([][]byte, packedformat.SectionCount)
	sections[0], _ = json.Marshal(Metadata{Engine: "go-embedded-word-prefix", FormatVersion: 2})
	text := []byte{0, 0, 0, 0}
	add := func(s string) uint32 {
		p := uint32(len(text))
		b := make([]byte, 4)
		binary.LittleEndian.PutUint32(b, uint32(len(s)))
		text = append(text, b...)
		text = append(text, s...)
		return p
	}
	code := add("RU")
	country := add("Russia")
	names := []string{"New York", "Санкт-Петербург", "Piter"}
	norms := []string{"new york", "санкт петербург", "piter"}
	div := make([]byte, 16)
	binary.LittleEndian.PutUint32(div, code)
	binary.LittleEndian.PutUint32(div[4:], country)
	sections[2] = div
	type suffix struct {
		a, off uint32
		s      string
	}
	var suffixes []suffix
	for n, name := range names {
		display, norm := add(name), add(norms[n])
		p := make([]byte, 60)
		binary.LittleEndian.PutUint64(p, uint64(n+1))
		binary.LittleEndian.PutUint64(p[8:], uint64(100-n))
		binary.LittleEndian.PutUint32(p[32:], 1)
		binary.LittleEndian.PutUint32(p[40:], display)
		sections[3] = append(sections[3], p...)
		a := make([]byte, 12)
		binary.LittleEndian.PutUint32(a, uint32(n))
		binary.LittleEndian.PutUint32(a[4:], display)
		binary.LittleEndian.PutUint32(a[8:], norm)
		sections[4] = append(sections[4], a...)
		suffixes = append(suffixes, suffix{uint32(n), 0, norms[n]})
		for j := 0; j < len(norms[n]); j++ {
			if norms[n][j] == ' ' && j+1 < len(norms[n]) {
				suffixes = append(suffixes, suffix{uint32(n), uint32(j + 1), norms[n][j+1:]})
			}
		}
	}
	sort.Slice(suffixes, func(a, b int) bool {
		if suffixes[a].s != suffixes[b].s {
			return suffixes[a].s < suffixes[b].s
		}
		return suffixes[a].a < suffixes[b].a
	})
	for _, s := range suffixes {
		b := make([]byte, 8)
		binary.LittleEndian.PutUint32(b, s.a)
		binary.LittleEndian.PutUint32(b[4:], s.off)
		sections[5] = append(sections[5], b...)
	}
	sections[1] = text
	out := make([]byte, packedformat.HeaderSize)
	copy(out, packedformat.Magic)
	binary.LittleEndian.PutUint32(out[8:], 2)
	for j, s := range sections {
		binary.LittleEndian.PutUint32(out[12+j*8:], uint32(len(out)))
		binary.LittleEndian.PutUint32(out[16+j*8:], uint32(len(s)))
		out = append(out, s...)
	}
	return string(out)
}

func TestWordPrefixSearch(t *testing.T) {
	i, err := Open(wordFixture(), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		q  string
		id int64
	}{{"new", 1}, {"yor", 1}, {"new yo", 1}, {"Пете", 2}, {"санкт-пете", 2}, {"санкт пете", 2}, {"Piter", 3}, {"етер", 0}} {
		t.Run(tc.q, func(t *testing.T) {
			got, err := i.Search(context.Background(), SearchRequest{Query: tc.q})
			if err != nil {
				t.Fatal(err)
			}
			if tc.id == 0 {
				if len(got) != 0 {
					t.Fatalf("got %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].GeonameID != tc.id {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestWordPrefixRejectsInvalidSuffixes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func([]byte)
	}{
		{"bad alias", func(b []byte) {
			off := binary.LittleEndian.Uint32(b[12+5*8:])
			binary.LittleEndian.PutUint32(b[off:], 99)
		}},
		{"inside word", func(b []byte) {
			off := binary.LittleEndian.Uint32(b[12+5*8:])
			binary.LittleEndian.PutUint32(b[off+4:], 1)
		}},
		{"out of range", func(b []byte) {
			off := binary.LittleEndian.Uint32(b[12+5*8:])
			binary.LittleEndian.PutUint32(b[off+4:], 999)
		}},
		{"unsorted", func(b []byte) {
			off := binary.LittleEndian.Uint32(b[12+5*8:])
			var a [8]byte
			copy(a[:], b[off:off+8])
			copy(b[off:off+8], b[off+8:off+16])
			copy(b[off+8:off+16], a[:])
		}},
		{"metadata version", func(b []byte) { binary.LittleEndian.PutUint32(b[8:], 1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := []byte(wordFixture())
			tc.mutate(b)
			if _, err := Open(string(b), DefaultOptions()); err == nil {
				t.Fatal("accepted invalid snapshot")
			}
		})
	}
}

func TestWordPrefixRejectsCollapsedShortQuery(t *testing.T) {
	i, err := Open(wordFixture(), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = i.Search(context.Background(), SearchRequest{Query: "--"}); err == nil {
		t.Fatal("accepted empty word key")
	}
}

func TestWordPrefixValidatesLengthAfterDashCollapse(t *testing.T) {
	i, err := Open(wordFixture(), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	got, err := i.Search(context.Background(), SearchRequest{Query: "new" + strings.Repeat("-", 80) + "yo"})
	if err != nil || len(got) != 1 || got[0].GeonameID != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err = i.Search(context.Background(), SearchRequest{Query: strings.Repeat("a", 81)}); err == nil {
		t.Fatal("accepted overlong query")
	}
}
