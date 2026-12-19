package main

import (
	"sort"
	"unicode/utf8"

	f "geo-by-alpha/internal/packedformat"
)

type wordPlace struct{ id, population int64 }
type wordAlias struct {
	place            uint32
	name, normalized string
}
type wordSuffix struct{ alias, offset uint32 }
type wordMatch struct{ alias, quality uint32 }

func buildWordIndex(b *builder, aliases []wordAlias, places []wordPlace) error {
	var suffixes []wordSuffix
	candidates := make(map[string][]wordMatch)
	for i, a := range aliases {
		for offset := 0; offset < len(a.normalized); {
			if offset == 0 || a.normalized[offset-1] == ' ' {
				suffix := a.normalized[offset:]
				if suffix != "" && suffix[0] != ' ' {
					suffixes = append(suffixes, wordSuffix{uint32(i), uint32(offset)})
					end := 0
					for n := 1; n <= 3 && end < len(suffix); n++ {
						_, size := utf8.DecodeRuneInString(suffix[end:])
						end += size
						if n >= 2 {
							key := suffix[:end]
							quality := uint32(2)
							if offset == 0 {
								quality = 1
								if key == a.normalized {
									quality = 0
								}
							}
							candidates[key] = append(candidates[key], wordMatch{uint32(i), quality})
						}
					}
				}
			}
			_, size := utf8.DecodeRuneInString(a.normalized[offset:])
			offset += size
		}
	}
	sort.Slice(suffixes, func(i, j int) bool {
		a, c := suffixes[i], suffixes[j]
		x, y := aliases[a.alias].normalized[a.offset:], aliases[c.alias].normalized[c.offset:]
		if x != y {
			return x < y
		}
		return a.alias < c.alias
	})
	for _, s := range suffixes {
		b.u32(f.WordSuffixesSection, s.alias)
		b.u32(f.WordSuffixesSection, s.offset)
	}
	keys := make([]string, 0, len(candidates))
	for k, v := range candidates {
		if utf8.RuneCountInString(k) == 2 || len(v) >= 1200 {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		best := make(map[uint32]wordMatch)
		for _, m := range candidates[key] {
			a := aliases[m.alias]
			old, ok := best[a.place]
			if !ok || m.quality < old.quality || (m.quality == old.quality && (a.name < aliases[old.alias].name || (a.name == aliases[old.alias].name && m.alias < old.alias))) {
				best[a.place] = m
			}
		}
		matches := make([]wordMatch, 0, len(best))
		for _, m := range best {
			matches = append(matches, m)
		}
		sort.Slice(matches, func(i, j int) bool {
			a, c := matches[i], matches[j]
			x, y := places[aliases[a.alias].place], places[aliases[c.alias].place]
			if x.population != y.population {
				return x.population > y.population
			}
			if a.quality != c.quality {
				return a.quality < c.quality
			}
			return x.id < y.id
		})
		start, err := ordinal(b.sections[f.MatchesSection].Len() / f.MatchSize)
		if err != nil {
			return err
		}
		count, err := ordinal(len(matches))
		if err != nil {
			return err
		}
		b.u32(f.KeysSection, b.ref(key))
		b.u32(f.KeysSection, start)
		b.u32(f.KeysSection, count)
		for _, m := range matches {
			b.u32(f.MatchesSection, m.alias)
			b.u32(f.MatchesSection, m.quality)
		}
	}
	return b.err
}
