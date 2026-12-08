// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"os"
	"strconv"
	"testing"

	"github.com/vivaui/viva/gfx"
)

// The detached window's action bar asks the cached selection whether the
// selection can be packed: a steady repaint must not sweep the folder again,
// whatever its size, and a mixed file/folder selection must offer Compress.
func TestSFTPWindowActionBarCompressServesACachedSelection(t *testing.T) {
	state, w, remote, host, _ := dualSFTPFixture(t, 1)
	view := w.view
	remote.mu.Lock()
	folder := remote.entries["/home/test"]
	for index := 0; index < 400; index++ {
		folder = append(folder, workbenchFileInfo{name: "file-" + strconv.Itoa(index), size: 5, mode: 0o644})
	}
	remote.entries["/home/test"] = folder
	remote.mu.Unlock()
	w.navigate(false, "/home/test")
	dualWait(t, state, w, host.windows[0].view, func() bool { return !w.view.busy && len(w.view.rows) == 402 })

	view.selectRow(sftpRowIndex(t, view, "notes.txt"), 0)
	view.selectRow(sftpRowIndex(t, view, "file-0"), gfx.ModifierControl)
	w.selectionChanged(false)
	var canvas gfx.Canvas
	size := gfx.Size{Width: 1000, Height: 760}
	compressAction := sftpWindowActions[sideIndex(false)].At(sftpWindowActionIndex(hitSFTPCompress))
	w.paint(&canvas, size)
	if _, ok := hitByID(&canvas, compressAction); !ok {
		t.Fatal("a mixed selection in the detached window has no Compress action")
	}
	if !w.selection(false).compressible {
		t.Fatal("a file and a folder were judged not packable")
	}

	scans := sftpSelectionScans
	for index := 0; index < 10; index++ {
		canvas.Reset()
		w.paint(&canvas, size)
	}
	if sftpSelectionScans != scans {
		t.Fatalf("steady paints re-scanned the selection %d more times", sftpSelectionScans-scans)
	}
	// The bar itself keeps its bounded, constant cost (measured 2026-12-08:
	// ~12 objects a paint); what must not happen is a per-frame selection
	// sweep, which the scan count above rules out.
	allocs := testing.AllocsPerRun(30, func() { canvas.Reset(); w.paint(&canvas, size) })
	if allocs > 64 {
		t.Fatalf("remote multi-selection action bar allocations=%v", allocs)
	}

	// A selected link cannot be packed; the cache says so without another
	// sweep, and the bar drops the action.
	remote.mu.Lock()
	remote.entries["/home/test"] = append(remote.entries["/home/test"],
		workbenchFileInfo{name: "shortcut", mode: os.ModeSymlink | 0o777})
	remote.mu.Unlock()
	w.navigate(false, "/home/test")
	dualWait(t, state, w, host.windows[0].view, func() bool { return !w.view.busy && len(w.view.rows) == 403 })
	linkIndex := sftpRowIndex(t, view, "shortcut")
	view.selectRow(linkIndex, 0)
	view.selectRow(sftpRowIndex(t, view, "notes.txt"), gfx.ModifierControl)
	w.selectionChanged(false)
	canvas.Reset()
	w.paint(&canvas, size)
	if w.selection(false).compressible {
		t.Fatal("a selected link was judged packable")
	}
	if _, ok := hitByID(&canvas, compressAction); ok {
		t.Fatal("a selection holding a link still offers Compress")
	}
}
