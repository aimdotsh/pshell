// Modified for pshell in 2026 under the Apache License, Version 2.0.

package buildinfo

import "testing"

func TestProductNameMatchesTheBuildTag(t *testing.T) {
	want, wantBadge := "pshell", ""
	if Development {
		want, wantBadge = "pshell Dev", "DEV"
	}
	if ProductName != want || Development != developmentBuild || DockBadge != wantBadge {
		t.Fatalf("ProductName = %q, want %q; Development = %t, want %t; DockBadge = %q, want %q",
			ProductName, want, Development, developmentBuild, DockBadge, wantBadge)
	}
}
