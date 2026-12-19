// Package packedformat defines the on-disk contract for a Go GeoNames snapshot.
package packedformat

const (
	Magic             = "GEOALPHA"
	Version           = 1
	WordPrefixVersion = 2
)

const (
	MetadataSection = iota
	TextSection
	DivisionsSection
	PlacesSection
	AliasesSection
	TrigramsSection
	PostingsSection
	KeysSection
	MatchesSection
	SectionCount
)

const (
	HeaderSize     = 12 + SectionCount*8
	DivisionSize   = 16
	PlaceSize      = 60
	AliasSize      = 12
	TrigramSize    = 20
	PostingSize    = 4
	KeySize        = 12
	MatchSize      = 8
	WordSuffixSize = 8
)

// Format 2 uses the same header and section numbering.
const WordSuffixesSection = TrigramsSection
