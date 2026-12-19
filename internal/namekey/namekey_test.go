package namekey

import "testing"

func TestNormalize(t *testing.T) {
	if got := Normalize("  ЁЖ\tＦＯＯ  "); got != "еж foo" {
		t.Fatalf("got %q", got)
	}
}
