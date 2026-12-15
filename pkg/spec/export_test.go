package spec

import "testing"

func SetMaxSpecBytes(t *testing.T, n int64) {
	t.Helper()
	orig := maxSpecBytes
	maxSpecBytes = n
	t.Cleanup(func() { maxSpecBytes = orig })
}
