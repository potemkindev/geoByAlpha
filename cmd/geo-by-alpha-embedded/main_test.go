package main

import (
	"io"
	"strings"
	"testing"
)

func TestVersionRejectsArguments(t *testing.T) {
	err := run([]string{"version", "--invalid"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "takes no arguments") {
		t.Fatalf("invalid version command: %v", err)
	}
}

func TestServeRejectsEmptyListenOverride(t *testing.T) {
	err := run([]string{"serve", "--listen", ""}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "listen address is empty") {
		t.Fatalf("invalid serve command: %v", err)
	}
}
