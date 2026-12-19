// Package embedded searches an immutable packed GeoNames snapshot.
package embedded

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"geo-by-alpha/internal/contract"
	"geo-by-alpha/internal/packedformat"
)

type Options = contract.Options
type Place = contract.Place
type Metadata = contract.Metadata
type SearchRequest = contract.SearchRequest

var ErrInvalidRequest = contract.ErrInvalidRequest
var ErrNotFound = contract.ErrNotFound
var DefaultOptions = contract.DefaultOptions

type Index struct {
	data     string
	sec      [packedformat.SectionCount]string
	opts     Options
	metadata Metadata
}

func u32(s string, off int) uint32 { return binary.LittleEndian.Uint32([]byte(s[off : off+4])) }
func u64(s string, off int) uint64 { return binary.LittleEndian.Uint64([]byte(s[off : off+8])) }
func invalid() error               { return fmt.Errorf("invalid packed snapshot") }
func Open(snapshot string, opts Options) (*Index, error) {
	if err := contract.ValidateOptions(opts); err != nil {
		return nil, err
	}
	if len(snapshot) < packedformat.HeaderSize || snapshot[:8] != packedformat.Magic {
		return nil, invalid()
	}
	version := u32(snapshot, 8)
	if version != packedformat.Version && version != packedformat.WordPrefixVersion {
		return nil, invalid()
	}
	i := &Index{data: snapshot, opts: opts}
	i.opts.CISCountryCodes = append([]string(nil), opts.CISCountryCodes...)
	end := uint64(packedformat.HeaderSize)
	for n := range i.sec {
		off, l := uint64(u32(snapshot, 12+n*8)), uint64(u32(snapshot, 16+n*8))
		if off != end || off+l > uint64(len(snapshot)) {
			return nil, invalid()
		}
		i.sec[n] = snapshot[off : off+l]
		end = off + l
	}
	if end != uint64(len(snapshot)) {
		return nil, invalid()
	}
	sizes := []int{1, 1, 16, 60, 12, 20, 4, 12, 8}
	if version == packedformat.WordPrefixVersion {
		sizes[5] = packedformat.WordSuffixSize
		if len(i.sec[6]) != 0 {
			return nil, invalid()
		}
	}
	for n, s := range i.sec {
		if len(s)%sizes[n] != 0 {
			return nil, invalid()
		}
	}
	if err := json.Unmarshal([]byte(i.sec[0]), &i.metadata); err != nil || i.metadata.FormatVersion != int(version) {
		return nil, invalid()
	}
	if len(i.sec[1]) < 4 || u32(i.sec[1], 0) != 0 {
		return nil, invalid()
	}
	if err := i.validate(); err != nil {
		return nil, err
	}
	return i, nil
}
func (i *Index) text(ref uint32) (string, bool) {
	if ref == 0 {
		return "", true
	}
	s := i.sec[1]
	p := uint64(ref)
	if p+4 > uint64(len(s)) {
		return "", false
	}
	n := uint64(u32(s, int(p)))
	if p+4+n > uint64(len(s)) {
		return "", false
	}
	v := s[p+4 : p+4+n]
	return v, utf8.ValidString(v)
}
func (i *Index) validate() error {
	text := i.sec[1]
	starts := make([]byte, (len(text)+7)/8)
	starts[0] = 1
	for p := 4; p < len(text); {
		if p+4 > len(text) {
			return invalid()
		}
		starts[p/8] |= 1 << uint(p%8)
		n := uint64(u32(text, p))
		if uint64(p)+4+n > uint64(len(text)) || !utf8.ValidString(text[p+4:int(uint64(p)+4+n)]) {
			return invalid()
		}
		p = int(uint64(p) + 4 + n)
	}
	check := func(s string, offsets ...int) bool {
		for _, o := range offsets {
			ref := u32(s, o)
			if uint64(ref) >= uint64(len(text)) || starts[ref/8]&(1<<uint(ref%8)) == 0 {
				return false
			}
		}
		return true
	}
	divs, places, aliases := i.sec[2], i.sec[3], i.sec[4]
	for p := 0; p < len(divs); p += 16 {
		if !check(divs[p:], 0, 4, 8, 12) {
			return invalid()
		}
	}
	var last uint64
	for p := 0; p < len(places); p += 60 {
		s := places[p:]
		id := u64(s, 0)
		lat, lon := math.Float64frombits(u64(s, 16)), math.Float64frombits(u64(s, 24))
		if math.IsNaN(lat) || math.IsNaN(lon) || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			return invalid()
		}
		if id == 0 || (p > 0 && id <= last) || id > math.MaxInt64 || u64(s, 8) > math.MaxInt64 || u32(s, 32) == 0 || uint64(u32(s, 32)) > uint64(len(divs)/16) || uint64(u32(s, 36)) > uint64(len(divs)/16) || !check(s, 40, 44, 48, 52, 56) {
			return invalid()
		}
		last = id
	}
	for p := 0; p < len(aliases); p += 12 {
		s := aliases[p:]
		if uint64(u32(s, 0)) >= uint64(len(places)/60) || !check(s, 4, 8) {
			return invalid()
		}
	}
	if i.metadata.FormatVersion == packedformat.WordPrefixVersion {
		suffixes := i.sec[5]
		var prevText string
		var prevAlias uint32
		for p := 0; p < len(suffixes); p += packedformat.WordSuffixSize {
			a, offset := u32(suffixes, p), u32(suffixes, p+4)
			if uint64(a) >= uint64(len(aliases)/12) {
				return invalid()
			}
			normalized := i.str(u32(aliases[int(a)*12:], 8))
			if uint64(offset) >= uint64(len(normalized)) || (offset > 0 && normalized[offset-1] != ' ') {
				return invalid()
			}
			text := normalized[offset:]
			if p > 0 && (text < prevText || (text == prevText && a <= prevAlias)) {
				return invalid()
			}
			prevText, prevAlias = text, a
		}
	} else {
		postings := i.sec[6]
		for p := 0; p < len(postings); p += 4 {
			if uint64(u32(postings, p)) >= uint64(len(aliases)/12) {
				return invalid()
			}
		}
		trigrams := i.sec[5]
		var prev [3]uint32
		for p := 0; p < len(trigrams); p += 20 {
			s := trigrams[p:]
			cur := [3]uint32{u32(s, 0), u32(s, 4), u32(s, 8)}
			if (p > 0 && compareTri(prev, cur) >= 0) || uint64(u32(s, 12))+uint64(u32(s, 16)) > uint64(len(postings)/4) {
				return invalid()
			}
			prev = cur
		}
	}
	matches := i.sec[8]
	for p := 0; p < len(matches); p += 8 {
		if uint64(u32(matches, p)) >= uint64(len(aliases)/12) || u32(matches, p+4) > 2 {
			return invalid()
		}
	}
	keys := i.sec[7]
	lastKey := ""
	for p := 0; p < len(keys); p += 12 {
		s := keys[p:]
		key, ok := i.text(u32(s, 0))
		if !ok || !check(s, 0) || (p > 0 && key <= lastKey) || uint64(u32(s, 4))+uint64(u32(s, 8)) > uint64(len(matches)/8) {
			return invalid()
		}
		lastKey = key
	}
	return nil
}
func compareTri(a, b [3]uint32) int {
	for j := range a {
		if a[j] < b[j] {
			return -1
		}
		if a[j] > b[j] {
			return 1
		}
	}
	return 0
}
func (i *Index) str(ref uint32) string { s, _ := i.text(ref); return s }
func (i *Index) division(id uint32, lang string) (string, string) {
	if id == 0 {
		return "", ""
	}
	d := i.sec[2][(id-1)*16:]
	code := i.str(u32(d, 0))
	name := i.str(u32(d, 4))
	pos := 12
	if lang == "ru" {
		pos = 8
	}
	if v := i.str(u32(d, pos)); v != "" {
		name = v
	}
	return code, name
}
func ptr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
func (i *Index) place(n uint32, lang string) Place {
	s := i.sec[3][n*60:]
	cc, cn := i.division(u32(s, 32), lang)
	if cn == "" {
		cn = cc
	}
	rc, rn := i.division(u32(s, 36), lang)
	name := i.str(u32(s, 40))
	pos := 48
	if lang == "ru" {
		pos = 44
	}
	if v := i.str(u32(s, pos)); v != "" {
		name = v
	}
	return Place{GeonameID: int64(u64(s, 0)), Population: int64(u64(s, 8)), Latitude: math.Float64frombits(u64(s, 16)), Longitude: math.Float64frombits(u64(s, 24)), CountryCode: cc, CountryName: cn, RegionCode: ptr(rc), RegionName: ptr(rn), Name: name, Timezone: ptr(i.str(u32(s, 52))), FeatureCode: i.str(u32(s, 56))}
}
func (i *Index) Metadata() Metadata              { return i.metadata.Clone() }
func (i *Index) Ready(ctx context.Context) error { return ctx.Err() }
func (i *Index) Close() error                    { return nil }
func (i *Index) Place(ctx context.Context, id int64, lang string) (Place, error) {
	if id <= 0 || !contract.ValidLanguage(lang) {
		return Place{}, fmt.Errorf("%w: id or language", ErrInvalidRequest)
	}
	if err := ctx.Err(); err != nil {
		return Place{}, err
	}
	if lang == "" {
		lang = "en"
	}
	s := i.sec[3]
	n := sort.Search(len(s)/60, func(n int) bool { return u64(s, n*60) >= uint64(id) })
	if n == len(s)/60 || u64(s, n*60) != uint64(id) {
		return Place{}, ErrNotFound
	}
	return i.place(uint32(n), lang), nil
}

type hit struct {
	place, alias, quality uint32
	population            uint64
	id                    uint64
	group                 int
	name                  string
}

func (i *Index) Search(ctx context.Context, req SearchRequest) ([]Place, error) {
	var q, lang string
	var count, limit int
	var err error
	if i.metadata.FormatVersion == packedformat.WordPrefixVersion {
		q, count, lang, limit, err = contract.PrepareWordSearch(i.opts, req)
	} else {
		q, count, lang, limit, err = contract.PrepareSearch(i.opts, req)
	}
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}

	keys := i.sec[7]
	k := sort.Search(len(keys)/12, func(n int) bool { return i.str(u32(keys, n*12)) >= q })
	projected := k < len(keys)/12 && i.str(u32(keys, k*12)) == q
	if projected {
		return i.searchProjected(ctx, keys[k*12:], lang, req.Country, limit)
	}
	hits := make([]hit, 0)
	add := func(a, quality uint32) {
		alias := i.sec[4][a*12:]
		p := u32(alias, 0)
		ps := i.sec[3][p*60:]
		cc, _ := i.division(u32(ps, 32), lang)
		if req.Country != "" && cc != req.Country {
			return
		}
		group := 2
		if cc == i.opts.HomeCountry {
			group = 0
		} else {
			for _, c := range i.opts.CISCountryCodes {
				if cc == c {
					group = 1
					break
				}
			}
		}
		hits = append(hits, hit{p, a, quality, u64(ps, 8), u64(ps, 0), group, i.str(u32(alias, 4))})
	}
	if i.metadata.FormatVersion == packedformat.WordPrefixVersion {
		suffixes := i.sec[5]
		suffixText := func(n int) string {
			s := suffixes[n*packedformat.WordSuffixSize:]
			a := u32(s, 0)
			return i.str(u32(i.sec[4][int(a)*12:], 8))[u32(s, 4):]
		}
		start := sort.Search(len(suffixes)/packedformat.WordSuffixSize, func(n int) bool { return suffixText(n) >= q })
		for n := start; n < len(suffixes)/packedformat.WordSuffixSize; n++ {
			if (n-start)%1024 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			if !strings.HasPrefix(suffixText(n), q) {
				break
			}
			s := suffixes[n*packedformat.WordSuffixSize:]
			a, offset := u32(s, 0), u32(s, 4)
			normalized := i.str(u32(i.sec[4][int(a)*12:], 8))
			quality := uint32(2)
			if normalized == q {
				quality = 0
			} else if offset == 0 {
				quality = 1
			}
			add(a, quality)
		}
	} else if count >= 3 {
		r := []rune(q)
		tr := i.sec[5]
		var start, n uint32
		found := false
		for x := 0; x+2 < len(r); x++ {
			t := [3]uint32{uint32(r[x]), uint32(r[x+1]), uint32(r[x+2])}
			j := sort.Search(len(tr)/20, func(j int) bool {
				s := tr[j*20:]
				return compareTri([3]uint32{u32(s, 0), u32(s, 4), u32(s, 8)}, t) >= 0
			})
			if j == len(tr)/20 {
				return []Place{}, nil
			}
			s := tr[j*20:]
			if compareTri([3]uint32{u32(s, 0), u32(s, 4), u32(s, 8)}, t) != 0 {
				return []Place{}, nil
			}
			if !found || u32(s, 16) < n {
				start, n = u32(s, 12), u32(s, 16)
				found = true
			}
		}
		for x := uint32(0); x < n; x++ {
			if x%1024 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			a := u32(i.sec[6], int(start+x)*4)
			alias := i.sec[4][a*12:]
			normalized := i.str(u32(alias, 8))
			if strings.Contains(normalized, q) {
				quality := uint32(2)
				if normalized == q {
					quality = 0
				} else if strings.HasPrefix(normalized, q) {
					quality = 1
				}
				add(a, quality)
			}
		}
	}
	// For each place select the best matching alias, including binary name tie-breaking.
	best := make(map[uint32]hit, len(hits))
	for _, h := range hits {
		old, ok := best[h.place]
		if !ok || h.quality < old.quality || (h.quality == old.quality && h.name < old.name) {
			best[h.place] = h
		}
	}
	hits = hits[:0]
	for _, h := range best {
		hits = append(hits, h)
	}
	sort.Slice(hits, func(a, b int) bool {
		x, y := hits[a], hits[b]
		if x.group != y.group {
			return x.group < y.group
		}
		if x.population != y.population {
			return x.population > y.population
		}
		if x.quality != y.quality {
			return x.quality < y.quality
		}
		return x.id < y.id
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]Place, 0, len(hits))
	for _, h := range hits {
		p := i.place(h.place, lang)
		p.MatchedName = h.name
		out = append(out, p)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// searchProjected consumes the pre-ranked, unique-place projection in source order.
func (i *Index) searchProjected(ctx context.Context, key, lang, country string, limit int) ([]Place, error) {
	start, n := u32(key, 4), u32(key, 8)
	capacity := limit
	if uint64(capacity) > uint64(n) {
		capacity = int(n)
	}
	var buckets [3][]uint32
	for x := uint32(0); x < n; x++ {
		if x%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		a := u32(i.sec[8], int(start+x)*8)
		alias := i.sec[4][a*12:]
		p := u32(alias, 0)
		ps := i.sec[3][p*60:]
		d := i.sec[2][(u32(ps, 32)-1)*16:]
		cc := i.str(u32(d, 0))
		if country != "" && cc != country {
			continue
		}
		group := 2
		if cc == i.opts.HomeCountry {
			group = 0
		} else {
			for _, c := range i.opts.CISCountryCodes {
				if cc == c {
					group = 1
					break
				}
			}
		}
		if len(buckets[group]) < limit {
			buckets[group] = append(buckets[group], a)
		}
		if (country != "" && len(buckets[group]) == limit) || len(buckets[0]) == limit {
			break
		}
	}
	selected := 0
	for _, bucket := range buckets {
		if len(bucket) >= capacity-selected {
			selected = capacity
			break
		}
		selected += len(bucket)
	}
	out := make([]Place, 0, selected)
	for _, bucket := range buckets {
		for _, a := range bucket {
			alias := i.sec[4][a*12:]
			p := i.place(u32(alias, 0), lang)
			p.MatchedName = i.str(u32(alias, 4))
			out = append(out, p)
			if len(out) == limit {
				break
			}
		}
		if len(out) == limit {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
