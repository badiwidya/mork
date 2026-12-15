package session

import "testing"

func TestSessionSetBaseDir(t *testing.T) {
	t.Parallel()

	s := New([]byte("# Snapshot\n"), 40, 10)
	s.SetBaseDir("/tmp/launch-dir")
	if s.baseDir != "/tmp/launch-dir" {
		t.Errorf("baseDir = %q, want %q", s.baseDir, "/tmp/launch-dir")
	}
}
