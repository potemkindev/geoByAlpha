package main

import "testing"

func TestCommandValidation(t *testing.T) {
	for _, args := range [][]string{nil, {"build"}, {"build", "--source-dir", "input"}, {"serve", "unexpected"}, {"unknown"}} {
		if err := run(args); err == nil {
			t.Errorf("run(%q) succeeded", args)
		}
	}
}
