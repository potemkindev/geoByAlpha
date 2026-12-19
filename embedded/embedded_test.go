package embedded

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"geo-by-alpha/internal/packedformat"
)

func fixture() string {
	sections := make([][]byte, packedformat.SectionCount)
	sections[0], _ = json.Marshal(Metadata{Engine: "go-embedded", FormatVersion: 1})
	text := []byte{0, 0, 0, 0}
	add := func(s string) uint32 {
		n := uint32(len(text))
		b := make([]byte, 4)
		binary.LittleEndian.PutUint32(b, uint32(len(s)))
		text = append(text, b...)
		text = append(text, s...)
		return n
	}
	code, name, ru, norm := add("RU"), add("Moscow"), add("Москва"), add("moscow")
	add("x\x00\x00\x00\x00")
	sections[1] = text
	div := make([]byte, 16)
	binary.LittleEndian.PutUint32(div, code)
	binary.LittleEndian.PutUint32(div[4:], name)
	sections[2] = div
	place := make([]byte, 60)
	binary.LittleEndian.PutUint64(place, 1)
	binary.LittleEndian.PutUint64(place[8:], 100)
	binary.LittleEndian.PutUint32(place[32:], 1)
	binary.LittleEndian.PutUint32(place[40:], name)
	binary.LittleEndian.PutUint32(place[44:], ru)
	sections[3] = place
	alias := make([]byte, 12)
	binary.LittleEndian.PutUint32(alias[4:], name)
	binary.LittleEndian.PutUint32(alias[8:], norm)
	sections[4] = alias
	tri := make([]byte, 20)
	binary.LittleEndian.PutUint32(tri, 'm')
	binary.LittleEndian.PutUint32(tri[4:], 'o')
	binary.LittleEndian.PutUint32(tri[8:], 's')
	binary.LittleEndian.PutUint32(tri[16:], 1)
	sections[5] = tri
	sections[6] = make([]byte, 4)
	out := make([]byte, packedformat.HeaderSize)
	copy(out, packedformat.Magic)
	binary.LittleEndian.PutUint32(out[8:], 1)
	for j, s := range sections {
		binary.LittleEndian.PutUint32(out[12+j*8:], uint32(len(out)))
		binary.LittleEndian.PutUint32(out[16+j*8:], uint32(len(s)))
		out = append(out, s...)
	}
	return string(out)
}
func TestSearchAndPlace(t *testing.T) {
	i, err := Open(fixture(), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	got, err := i.Search(context.Background(), SearchRequest{Query: "mos", Language: "ru"})
	if err != nil || len(got) != 1 || got[0].Name != "Москва" || got[0].MatchedName != "Moscow" {
		t.Fatalf("search: %+v %v", got, err)
	}
	p, err := i.Place(context.Background(), 1, "en")
	if err != nil || p.Name != "Moscow" {
		t.Fatalf("place: %+v %v", p, err)
	}
}
func TestRejectTruncatedSnapshot(t *testing.T) {
	s := fixture()
	if _, err := Open(s[:len(s)-1], DefaultOptions()); err == nil {
		t.Fatal("accepted truncated snapshot")
	}
}

func TestCancelledRequests(t *testing.T) {
	i, err := Open(fixture(), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := i.Search(ctx, SearchRequest{Query: "mos"}); err != context.Canceled {
		t.Fatalf("search: %v", err)
	}
	if _, err := i.Place(ctx, 1, ""); err != context.Canceled {
		t.Fatalf("place: %v", err)
	}
	if err := i.Ready(ctx); err != context.Canceled {
		t.Fatalf("ready: %v", err)
	}
}
func TestRejectInvalidAliasReference(t *testing.T) {
	b := []byte(fixture())
	off := binary.LittleEndian.Uint32(b[12+packedformat.AliasesSection*8:])
	binary.LittleEndian.PutUint32(b[off:], 99)
	if _, err := Open(string(b), DefaultOptions()); err == nil {
		t.Fatal("accepted invalid place reference")
	}
}

func TestRejectStringReferenceInsideRecord(t *testing.T) {
	b := []byte(fixture())
	textOff := binary.LittleEndian.Uint32(b[12+packedformat.TextSection*8:])
	aliasOff := binary.LittleEndian.Uint32(b[12+packedformat.AliasesSection*8:])
	pos := strings.Index(string(b[textOff:]), "x\x00\x00\x00\x00")
	if pos < 0 {
		t.Fatal("fixture missing text")
	}
	binary.LittleEndian.PutUint32(b[aliasOff+4:], uint32(pos+1))
	if _, err := Open(string(b), DefaultOptions()); err == nil {
		t.Fatal("accepted reference inside string")
	}
}

func TestRejectInvalidCoordinates(t *testing.T) {
	for _, tc := range []struct {
		name   string
		offset int
		value  float64
	}{
		{"latitude NaN", 16, math.NaN()}, {"latitude infinity", 16, math.Inf(1)}, {"latitude high", 16, 90.01}, {"latitude low", 16, -90.01},
		{"longitude NaN", 24, math.NaN()}, {"longitude infinity", 24, math.Inf(-1)}, {"longitude high", 24, 180.01}, {"longitude low", 24, -180.01},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := []byte(fixture())
			off := binary.LittleEndian.Uint32(b[12+packedformat.PlacesSection*8:])
			binary.LittleEndian.PutUint64(b[int(off)+tc.offset:], math.Float64bits(tc.value))
			if _, err := Open(string(b), DefaultOptions()); err == nil {
				t.Fatal("accepted invalid coordinate")
			}
		})
	}
}

func projectedFixture() string {
	base := fixture()
	sections := make([][]byte, packedformat.SectionCount)
	for j := range sections {
		off, n := u32(base, 12+j*8), u32(base, 16+j*8)
		sections[j] = append([]byte(nil), base[off:off+n]...)
	}
	add := func(s string) uint32 {
		off := uint32(len(sections[1]))
		b := make([]byte, 4)
		binary.LittleEndian.PutUint32(b, uint32(len(s)))
		sections[1] = append(sections[1], b...)
		sections[1] = append(sections[1], s...)
		return off
	}
	ru, by, us, key, name := add("RU"), add("BY"), add("US"), add("sa"), add("Sample")
	sections[2] = make([]byte, 3*16)
	for j, ref := range []uint32{ru, by, us} {
		binary.LittleEndian.PutUint32(sections[2][j*16:], ref)
	}
	const n = 1100
	sections[3] = make([]byte, n*60)
	sections[4] = make([]byte, n*12)
	sections[5] = nil
	sections[6] = nil
	sections[7] = make([]byte, 12)
	sections[8] = make([]byte, n*8)
	binary.LittleEndian.PutUint32(sections[7], key)
	binary.LittleEndian.PutUint32(sections[7][8:], n)
	for j := 0; j < n; j++ {
		p := sections[3][j*60:]
		binary.LittleEndian.PutUint64(p, uint64(j+1))
		binary.LittleEndian.PutUint64(p[8:], uint64(n-j))
		country := uint32(3)
		if j == 1 {
			country = 2
		}
		if j == 2 || j == 3 {
			country = 1
		}
		binary.LittleEndian.PutUint32(p[32:], country)
		binary.LittleEndian.PutUint32(p[40:], name)
		a := sections[4][j*12:]
		binary.LittleEndian.PutUint32(a, uint32(j))
		binary.LittleEndian.PutUint32(a[4:], name)
		binary.LittleEndian.PutUint32(a[8:], key)
		binary.LittleEndian.PutUint32(sections[8][j*8:], uint32(j))
	}
	out := make([]byte, packedformat.HeaderSize)
	copy(out, packedformat.Magic)
	binary.LittleEndian.PutUint32(out[8:], 1)
	for j, s := range sections {
		binary.LittleEndian.PutUint32(out[12+j*8:], uint32(len(out)))
		binary.LittleEndian.PutUint32(out[16+j*8:], uint32(len(s)))
		out = append(out, s...)
	}
	return string(out)
}

type checkCountContext struct {
	context.Context
	checks int
}

func (c *checkCountContext) Err() error {
	c.checks++
	if c.checks >= 4 {
		return context.Canceled
	}
	return nil
}
func TestProjectedOrderingAndEarlyExit(t *testing.T) {
	i, err := Open(projectedFixture(), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, country string
		limit         int
		ids           []int64
		early         bool
	}{
		{"home early", "", 2, []int64{3, 4}, true}, {"country early", "US", 2, []int64{1, 5}, true}, {"group order", "", 4, []int64{3, 4, 2, 1}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ctx context.Context = context.Background()
			if tc.early {
				ctx = &checkCountContext{Context: ctx}
			}
			got, err := i.Search(ctx, SearchRequest{Query: "sa", Country: tc.country, Limit: tc.limit})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.ids) {
				t.Fatalf("got %d results", len(got))
			}
			for j, id := range tc.ids {
				if got[j].GeonameID != id {
					t.Fatalf("got %+v, want IDs %v", got, tc.ids)
				}
			}
		})
	}
}

func TestProjectedCustomCountryGroups(t *testing.T) {
	opts := DefaultOptions()
	opts.HomeCountry = "US"
	opts.CISCountryCodes = []string{"RU"}
	i, err := Open(projectedFixture(), opts)
	if err != nil {
		t.Fatal(err)
	}
	got, err := i.Search(context.Background(), SearchRequest{Query: "sa", Limit: 4})
	if err != nil {
		t.Fatal(err)
	}
	for j, id := range []int64{1, 5, 6, 7} {
		if len(got) != 4 || got[j].GeonameID != id {
			t.Fatalf("unexpected custom group ordering: %+v", got)
		}
	}
}
