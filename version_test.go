package main

import (
	"testing"

	"github.com/inifikry/crest-trakteer/internal/core"
)

// TestPluginUIVersion memastikan baris versi di dalam UI plugin
// menampilkan versi lengkap exe ini (mis. 0.2.0-rc.13). Manifest
// tetap memakai versi X.Y.Z polos karena Crest menolak suffix rc.
func TestPluginUIVersion(t *testing.T) {
	if err := core.CheckPluginUIVersion(fullVersion()); err != nil {
		t.Error(err)
	}
}
