package main

import "testing"

func TestRun(t *testing.T) {
	t.Parallel()

	if got := run(); got != 0 {
		t.Fatalf("run() = %d, want 0", got)
	}
}
