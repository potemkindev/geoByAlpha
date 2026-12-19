package namekey

import "testing"

func TestWordKeyTreatsDashesAsSpaces(t *testing.T) {
	got := WordKey(Normalize("  Санкт‑Петербург — Невский  "))
	if got != "санкт петербург невский" {
		t.Fatalf("word key %q", got)
	}
}
