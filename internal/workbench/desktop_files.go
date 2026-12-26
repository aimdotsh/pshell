// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"pshell/internal/desktop"
)

// Files go from this computer to a remote desktop through the remote clipboard:
// the user copies files here (or drops them on the picture) and pastes them in
// the remote system, which then reads them from this computer (RDP's clipboard
// file transfer). The list is made off the goroutine that paints, because it
// walks folders, and what happened is shown when the result is picked up.

// desktopFiles is a desktop session's side of that transfer.
type desktopFiles struct {
	// remote is the session when its protocol can take files, nil for one that
	// cannot (VNC).
	remote desktop.FileClipboard
	// sentKey says what was last offered or refused, so the same copied files
	// are not offered again by every click; it is empty while the clipboard holds
	// no files, so copying them again offers them again.
	sentKey string
	// declinedKey is the last list the user refused to send. An automatic offer
	// of it stays quiet, while an explicit paste asks again.
	declinedKey string
	// readyKey is the list the remote clipboard actually holds, set only after a
	// successful offer, so a paste key is pressed only for content that is there.
	// publishedSeq is the supply that success belonged to: a supply with a
	// greater sequence started since may have replaced the remote clipboard, so
	// readyKey no longer speaks for what is there until that supply's own result
	// is consumed.
	readyKey     string
	publishedSeq uint64
	// dropped says the remote clipboard holds files the user dropped on the
	// picture, which the local clipboard has not been changed since: a paste
	// shortcut pastes those.
	dropped bool
	// pasteSeq counts the file supplies a paste could wait for. pendingPasteSeq
	// is the supply a pressed paste chord is waiting for, and pendingPasteShare
	// the sharing version it was pressed under: only a successful result of that
	// supply, under the sharing state it was asked in, presses the paste key.
	pasteSeq          uint64
	pendingPasteSeq   uint64
	pendingPasteShare uint64
	// lastSupplyFailed says the newest supply ended in failure, so an explicit
	// paste retries it even though the seen key (sentKey) still names it —
	// while the automatic sync keeps suppressing the seen key.
	lastSupplyFailed bool
	// runningSeq/runningKey and queuedSeq/queuedKey (runningDrop/queuedDrop for
	// a drop) are the supplies the offer goroutine is working through, so a
	// paste pressed while they run can name the one of its own files.
	runningSeq  uint64
	runningKey  string
	runningDrop bool
	queuedSeq   uint64
	queuedKey   string
	queuedDrop  bool
	// latestSeq and latestKey are the newest keyed supply handed to the offer
	// goroutine, so an older result cannot report its key as the last offered
	// one after a newer request took over.
	latestSeq uint64
	latestKey string

	// receiving is how far the files the remote copied have been saved, while
	// isReceiving; receiveText is its card's byte line.
	receiving   desktop.FileProgress
	isReceiving bool
	receiveText transferText

	// promised says the remote clipboard's files are on this computer's
	// clipboard as promises, promiseVersion names the remote list they read,
	// and promiseSeq names the promise last made. promiseReleased is the
	// platform's release callback, which may run on any goroutine: it holds the
	// seq of the promise the clipboard no longer has.
	promised        bool
	promiseVersion  uint64
	promiseSeq      uint64
	promiseReleased atomic.Uint64

	mu      sync.Mutex
	running bool
	queued  *fileOfferRequest // the latest request made while another was running
	results []fileOfferResult // finished, not yet shown
}

// fileOfferRequest is files to offer: the copied files the clipboard sync found
// (key is their filesKey), or files the user dropped on the picture (no key), whose
// outcome is told with a notice.
type fileOfferRequest struct {
	paths      []string
	promise    *desktopPromisedClipboard
	promiseSeq uint64
	count      int
	key        string
	explicit   bool
	dropped    bool
	// seq names this supply, so a paste chord pressed for it is pressed only for
	// its own successful result.
	seq uint64
}

type fileOfferResult struct {
	request fileOfferRequest
	offer   desktop.FileOffer
	err     error
}

// busy reports whether an offer is being made or its outcome is waiting to be shown.
func (files *desktopFiles) busy() bool {
	files.mu.Lock()
	defer files.mu.Unlock()
	return files.running || len(files.results) > 0
}

// filesKey identifies a list of copied files by their paths and what the top
// level of it was last changed at, so that a file edited since it was offered
// is offered again: its old list would be refused when the remote pastes it.
func filesKey(paths []string) string {
	var key strings.Builder
	for _, path := range paths {
		key.WriteString(path)
		if info, err := os.Stat(path); err == nil {
			key.WriteByte('\x00')
			key.WriteString(strconv.FormatInt(info.Size(), 10))
			key.WriteByte('\x00')
			key.WriteString(strconv.FormatInt(info.ModTime().UnixNano(), 10))
		}
		key.WriteByte('\n')
	}
	return key.String()
}

// syncClipboardFiles offers the files the system clipboard holds to the remote
// and reports whether it holds any. Those files stand for the clipboard: a file
// manager also leaves the files' names there as text, which must not be sent
// instead of them. An automatic offer is confirmed first; a refused list is
// remembered so it is not offered again by every click.
func (state *State) syncClipboardFiles(view *desktopView) bool {
	paths, err := state.options.ClipboardFiles()
	if err == nil && len(paths) > 0 {
		key := filesKey(paths)
		if key == view.files.sentKey || key == view.files.declinedKey {
			return true
		}
		state.offerDesktopClipboardFiles(view, fileOfferRequest{paths: paths, count: len(paths), key: key})
		return true
	}
	if holder, seq, count, ok := state.livePromisedFiles(); ok {
		key := promiseFilesKey(seq)
		if view.files.promised && view.files.promiseSeq == seq {
			// 当前主机正是这份 Promise 文件的来源，绝不回传给自己。
			return true
		}
		if key == view.files.sentKey || key == view.files.declinedKey {
			return true
		}
		state.offerDesktopClipboardFiles(view, fileOfferRequest{promise: holder, promiseSeq: seq, count: count, key: key})
		return true
	}
	view.files.sentKey = ""
	return false
}

// offerDesktopClipboardFiles asks before the copied files cross to the remote.
func (state *State) offerDesktopClipboardFiles(view *desktopView, request fileOfferRequest) {
	key := request.key
	version := view.clipboardVersion
	count := request.count
	if count == 0 {
		count = len(request.paths)
	}
	state.askDesktopClipboard(desktopClipboardPrompt{
		sessionID:    state.desktopViewSessionID(view),
		shareVersion: version,
		direction:    desktopClipboardOut,
		kind:         desktopClipboardFiles,
		description:  state.desktopClipboardDescription(desktopClipboardOut, desktopClipboardFiles, state.desktopViewAddress(view), count),
		approve: func() {
			if !view.clipboard || view.ended || view.clipboardVersion != version {
				return
			}
			// The files replace what the remote clipboard held, so the next text or
			// picture is offered again even when it is the same as before the files.
			view.files.sentKey, view.files.dropped, view.files.declinedKey = key, false, ""
			view.files.readyKey = ""
			view.sentClip, view.sentImage = "", imageDigest{}
			state.offerDesktopFiles(view, request)
		},
		decline: func() {
			if key != "" {
				view.files.declinedKey = key
			}
		},
	})
}

// dropDesktopFiles offers files the user dropped on the picture. The local
// clipboard is taken as already seen, so the next click does not replace what
// was just dropped with a clipboard the user copied before: that changes the
// remote only once the user copies something new.
func (state *State) dropDesktopFiles(view *desktopView, paths []string) {
	if text, err := state.options.ClipboardText(); err == nil {
		view.sentClip = text
	}
	if copied, err := state.options.ClipboardFiles(); err == nil {
		view.files.sentKey = filesKey(copied)
	} else {
		view.files.sentKey = ""
	}
	// A picture the clipboard holds is taken as already seen too: the text path
	// above remembers the clipboard's words, but a clipboard of a picture and no
	// words has none to remember.
	if view.sentClip == "" {
		_, view.sentImage, _ = state.clipboardImage()
	}
	view.files.dropped = false
	// No key: what the clipboard sync last saw stays what it saw, so a click does
	// not offer the clipboard's own files over the dropped ones.
	state.offerDesktopFiles(view, fileOfferRequest{paths: paths, explicit: true, dropped: true})
}

// pasteFiles handles a paste shortcut when files are what should be pasted: the
// system clipboard holds files, or the files the user dropped are still the
// remote clipboard. The remote pastes them itself, so the shortcut becomes the
// remote's own: Ctrl+V, pressed once the files are on the remote clipboard. It
// reports false when the paste is a paste of text.
func (state *State) pasteFiles(view *desktopView) bool {
	files := &view.files
	if files.remote == nil || !view.clipboard || view.ended {
		return false
	}
	if paths, err := state.options.ClipboardFiles(); err == nil && len(paths) > 0 {
		return state.requestFilePaste(view, paths)
	}
	if holder, seq, count, ok := state.livePromisedFiles(); ok {
		if files.promised && files.promiseSeq == seq {
			return false
		}
		return state.requestFileOfferPaste(view, fileOfferRequest{promise: holder, promiseSeq: seq, count: count, key: promiseFilesKey(seq)})
	}
	if files.dropped {
		if text, _ := state.options.ClipboardText(); text == view.sentClip {
			return state.pressPasteWhenReady(view)
		}
		files.dropped = false
	}
	return false
}

// requestFilePaste 将本机文件路径列表推送至远端剪贴板并在完成后触发粘贴按键。
func (state *State) requestFilePaste(view *desktopView, paths []string) bool {
	return state.requestFileOfferPaste(view, fileOfferRequest{paths: paths, count: len(paths), key: filesKey(paths)})
}

// requestFileOfferPaste offers the copied files to the remote and reports that the
// paste is handled. The paste key is pressed only once the offer succeeded, so
// a failed or refused offer never pastes what the remote clipboard held
// before.
func (state *State) requestFileOfferPaste(view *desktopView, base fileOfferRequest) bool {
	files := &view.files
	key := base.key
	if files.dropped && key == files.sentKey {
		// The remote clipboard still holds the files the user dropped; the
		// clipboard's own files are not offered over them.
		return state.pressPasteWhenReady(view)
	}
	if view.pasteFastPathChordForKey(key) {
		return true
	}
	files.pasteSeq++
	seq := files.pasteSeq
	if key != files.sentKey {
		files.sentKey, files.dropped = key, false
		req := base
		req.seq = seq
		if state.offerDesktopFiles(view, req) {
			files.bindPaste(seq, view.clipboardVersion)
		}
		return true
	}
	if files.busy() {
		// An offer for these very files is running or waiting: the paste follows
		// that supply, so an earlier or a different one presses nothing. The
		// target is selected and bound in one locked step.
		files.bindPasteForKey(key, view.clipboardVersion)
		return true
	}
	if files.lastSupplyFailed {
		// The newest supply for these files failed: an explicit paste retries it
		// (the automatic sync keeps suppressing the seen key). The retry is
		// marked as paste-triggered, so its own NotReady failure keeps the seen
		// key instead of re-listing the files for the automatic sync; the key is
		// pressed only once the retry succeeded.
		files.pasteSeq++
		retry := files.pasteSeq
		req := base
		req.seq = retry
		req.explicit = true
		if state.offerDesktopFiles(view, req) {
			files.bindPaste(retry, view.clipboardVersion)
		}
		return true
	}
	// The offer for this list did not reach the remote; do not paste old content.
	return true
}

// pressPasteWhenReady presses the remote's paste chord now, or after the supply
// that is still being made: the chord is bound to that supply, so an earlier
// one finishing does not press it.
func (state *State) pressPasteWhenReady(view *desktopView) bool {
	files := &view.files
	if files.busy() {
		// The drop's own supply is still being made: the paste follows it,
		// selected and bound in one locked step.
		files.bindPasteForDrop(view.clipboardVersion)
		return true
	}
	// The chord goes out only when the dropped files are still what the remote
	// clipboard holds — checked and pressed under the same lock the worker
	// advances under.
	files.mu.Lock()
	defer files.mu.Unlock()
	if files.dropped && !files.supersededLocked() {
		view.pasteChord()
	}
	return true
}

// pasteTargetSeqFor names the supply of the files called key that a paste
// pressed now would follow: the request waiting to be made, the one running, or
// the one whose finished result has not been picked up yet — whichever is the
// newest of that same key. Zero says there is none, and a paste bound to it
// presses nothing.
func (files *desktopFiles) pasteTargetSeqFor(key string) uint64 {
	files.mu.Lock()
	defer files.mu.Unlock()
	return files.targetSeqLocked(key)
}

// targetSeqLocked is pasteTargetSeqFor under the held lock.
func (files *desktopFiles) targetSeqLocked(key string) uint64 {
	if files.queued != nil && files.queuedKey == key {
		return files.queuedSeq
	}
	if files.running && files.runningKey == key {
		return files.runningSeq
	}
	// A finished supply older than the one running has been or is being
	// overwritten by it: not a valid target any more.
	for index := len(files.results) - 1; index >= 0; index-- {
		result := files.results[index]
		if result.request.key == key {
			if files.running && result.request.seq < files.runningSeq {
				return 0
			}
			return result.request.seq
		}
	}
	return 0
}

// bindPaste binds the pressed paste to the supply called seq under the lock, so
// the worker's supply switch cannot interleave with the binding.
func (files *desktopFiles) bindPaste(seq, share uint64) {
	files.mu.Lock()
	defer files.mu.Unlock()
	files.pendingPasteSeq, files.pendingPasteShare = seq, share
}

// revokePaste clears a paste waiting for a supply, under the lock: lifecycle
// events (sharing off, session switch, disconnect) revoke it, and the worker's
// supply switch can no longer race the clearing.
func (files *desktopFiles) revokePaste() {
	files.mu.Lock()
	defer files.mu.Unlock()
	files.pendingPasteSeq = 0
	files.pendingPasteShare = 0
}

// pasteFastPathChordForKey presses the paste chord for the files named by key
// when, in one locked critical section, the remote clipboard provably holds
// exactly those files — readyKey matches and nothing newer is queued, running
// or published-but-unconsumed — and no worker start can slip between the check
// and the key. It reports whether the chord went out.
func (view *desktopView) pasteFastPathChordForKey(key string) bool {
	files := &view.files
	files.mu.Lock()
	defer files.mu.Unlock()
	if files.readyKey != key || files.supersededLocked() {
		return false
	}
	if files.running || files.queued != nil || len(files.results) > 0 {
		// A supply is in flight or its result is waiting to be consumed: the
		// remote clipboard may hold something newer than readyKey.
		return false
	}
	view.pasteChord()
	return true
}

// supersededLocked reports, under the held lock, that a supply newer than the
// one whose success readyKey names has been queued, started or has published
// without its result being consumed yet.
func (files *desktopFiles) supersededLocked() bool {
	if files.running && files.runningSeq > files.publishedSeq {
		return true
	}
	if files.queued != nil && files.queuedSeq > files.publishedSeq {
		return true
	}
	for index := len(files.results) - 1; index >= 0; index-- {
		if files.results[index].request.seq > files.publishedSeq {
			return true
		}
	}
	return false
}

// bindPasteForKey selects the supply of the files called key and binds the
// pressed paste to it in one locked step: a worker that advances to a newer
// supply between the two cannot be missed, and the binding is refused when the
// target has already been superseded. It returns the bound supply's sequence.
func (files *desktopFiles) bindPasteForKey(key string, share uint64) uint64 {
	files.mu.Lock()
	defer files.mu.Unlock()
	seq := files.targetSeqLocked(key)
	if seq == 0 {
		return 0
	}
	files.pendingPasteSeq, files.pendingPasteShare = seq, share
	return seq
}

// bindPasteForDrop selects the supply of a dropped selection that a paste
// pressed now would follow and binds the paste to it in one locked step. A
// supply already superseded by a newer started one is refused.
func (files *desktopFiles) bindPasteForDrop(share uint64) {
	files.mu.Lock()
	defer files.mu.Unlock()
	var seq uint64
	if files.queued != nil && files.queuedDrop {
		seq = files.queuedSeq
	} else if files.running && files.runningDrop {
		seq = files.runningSeq
	} else {
		for index := len(files.results) - 1; index >= 0; index-- {
			if files.results[index].request.dropped {
				seq = files.results[index].request.seq
				break
			}
		}
	}
	if seq == 0 || files.runningSeq > seq {
		return
	}
	files.pendingPasteSeq, files.pendingPasteShare = seq, share
}

// runningForTest reports whether the offer goroutine is working through a
// supply, for the supply-binding tests.
func (files *desktopFiles) runningForTest() bool {
	files.mu.Lock()
	defer files.mu.Unlock()
	return files.running
}

// pendingResultsForTest reports how many finished offers are waiting to be
// picked up, for the supply-binding tests.
func (files *desktopFiles) pendingResultsForTest() int {
	files.mu.Lock()
	defer files.mu.Unlock()
	return len(files.results)
}

// pastePending reports whether a paste chord is waiting for a file supply, so a
// repeat of the chord is consumed instead of forwarded.
func (view *desktopView) pastePending() bool {
	files := &view.files
	files.mu.Lock()
	defer files.mu.Unlock()
	return files.pendingPasteSeq != 0
}

// pasteChord presses Ctrl+V on the remote side and lets go of it.
func (view *desktopView) pasteChord() {
	view.remoteControlChord('v')
}

// offerDesktopFiles makes the list of files and gives it to the remote on a
// goroutine of its own. A request made while one is running replaces any
// waiting. It reports whether an offer was started, so a caller knows whether
// there will be a result to wait for.
func (state *State) offerDesktopFiles(view *desktopView, request fileOfferRequest) bool {
	files := &view.files
	if request.seq == 0 {
		files.pasteSeq++
		request.seq = files.pasteSeq
	}
	if files.remote == nil || view.ended || !view.clipboard {
		if request.explicit {
			message := state.messages.Tools.DesktopFilesUnsupported
			if files.remote != nil && !view.clipboard {
				message = state.messages.Tools.DesktopFilesClipboardOff
			}
			state.fileOpenNotice(nil, state.messages.Tools.DesktopFilesTitle, message, components.ToastWarning)
		}
		return false
	}
	// Every supply — keyed offers and drops alike — advances the sequence, so
	// all ordering judgments compare against the newest supply started. The
	// keyed dedupe state is maintained separately.
	files.mu.Lock()
	files.latestSeq = request.seq
	if request.key != "" {
		files.latestKey = request.key
	}
	// A supply newer than the one whose success readyKey names: whatever the
	// remote clipboard holds after it is no longer described by readyKey, and
	// a dropped selection is replaced as well.
	if request.seq > files.publishedSeq {
		files.readyKey = ""
		files.dropped = false
	}
	if files.running {
		// A newer supply takes the slot while a paste waits for the older one:
		// the older chord is revoked before it can go out, since the newer
		// supply is about to replace what the remote clipboard holds.
		if files.pendingPasteSeq != 0 && files.pendingPasteSeq < request.seq {
			files.pendingPasteSeq = 0
		}
		files.queued = &request
		files.queuedSeq, files.queuedKey, files.queuedDrop = request.seq, request.key, request.dropped
		files.mu.Unlock()
		return true
	}
	files.running = true
	files.runningSeq, files.runningKey, files.runningDrop = request.seq, request.key, request.dropped
	if files.pendingPasteSeq != 0 && files.pendingPasteSeq < request.seq {
		files.pendingPasteSeq = 0
	}
	files.mu.Unlock()
	remote, invalidate := files.remote, state.options.Invalidate
	go func() {
		for {
			var offer desktop.FileOffer
			var err error
			if request.promise != nil {
				var staged []string
				var skipped int
				var firstSkipped string
				var release func()
				staged, skipped, firstSkipped, release, err = request.promise.stage(request.promiseSeq)
				if err == nil {
					if receiver, ok := remote.(interface {
						SetStagedClipboardFiles([]string, func()) (desktop.FileOffer, error)
					}); ok {
						offer, err = receiver.SetStagedClipboardFiles(staged, release)
					} else {
						// Synchronous receivers consume the files before returning.
						offer, err = remote.SetClipboardFiles(staged)
						release()
					}
					offer.Skipped += skipped
					if offer.FirstSkipped == "" {
						offer.FirstSkipped = firstSkipped
					}
				} else {
					offer.Skipped, offer.FirstSkipped = skipped, firstSkipped
				}
			} else {
				offer, err = remote.SetClipboardFiles(request.paths)
			}
			files.mu.Lock()
			files.results = append(files.results, fileOfferResult{request: request, offer: offer, err: err})
			next := files.queued
			files.queued = nil
			if next == nil {
				files.running = false
				files.runningSeq, files.runningKey, files.runningDrop = 0, "", false
			} else {
				files.runningSeq, files.runningKey, files.runningDrop = next.seq, next.key, next.dropped
				files.queuedSeq, files.queuedKey, files.queuedDrop = 0, "", false
				// The worker started the newer supply before the UI pressed the
				// chord for the older one: the newer supply overwrites the
				// remote clipboard, so the older chord is revoked.
				if files.pendingPasteSeq != 0 && files.pendingPasteSeq < next.seq {
					files.pendingPasteSeq = 0
				}
			}
			files.mu.Unlock()
			if invalidate != nil {
				invalidate()
			}
			if next == nil {
				return
			}
			request = *next
		}
	}()
	return true
}

// finishFileOffers shows the outcome of the offers that have finished. A drop
// says what happened with a notice; copied files that the clipboard sync offered
// say it on the status line, and fail silently, since the user only copied.
func (state *State) finishFileOffers(view *desktopView) {
	files := &view.files
	// The whole batch — binding consumption, chord commit and the switch to a
	// newer supply — runs under the same lock the worker advances under, so the
	// key press is ordered against the supply switch.
	files.mu.Lock()
	defer files.mu.Unlock()
	results := files.results
	files.results = nil
	// A paste chord waiting for a supply is pressed only when that supply is
	// still the effective one: a newer successful supply in this batch has
	// replaced what the remote clipboard holds, and the chord for the older one
	// is revoked rather than pressed.
	overridden := false
	if files.pendingPasteSeq != 0 {
		for _, result := range results {
			if result.err == nil && result.request.seq > files.pendingPasteSeq {
				overridden = true
				break
			}
		}
	}
	for _, result := range results {
		// Only the newest keyed supply speaks for what was offered last: an
		// older result must not report its key over a request that already took
		// over the slot.
		if result.request.key != "" && result.request.seq == files.latestSeq && !errors.Is(result.err, desktop.ErrClipboardNotReady) {
			files.sentKey = result.request.key
		}
		if result.err == nil {
			// Only the newest supply speaks for the remote clipboard: an older
			// success consumed after a newer supply was queued or started must
			// not re-arm readiness or drop reuse for content that supply has
			// replaced, and must not clear the retry flag the newer supply's
			// failure set.
			if result.request.seq >= files.latestSeq {
				files.dropped = result.request.dropped
				files.readyKey = result.request.key
				files.publishedSeq = result.request.seq
				files.lastSupplyFailed = false
			}
		} else if result.request.seq >= files.latestSeq {
			// The newest supply failed: an explicit paste may retry it, while
			// readiness and drop reuse stay invalid.
			files.lastSupplyFailed = true
		}
		if result.request.dropped && (result.err != nil || result.request.seq < files.latestSeq) {
			// A drop that failed, or whose success was superseded by a newer
			// supply, no longer describes the remote clipboard.
			files.dropped = false
		}
		if files.pendingPasteSeq != 0 && result.request.seq == files.pendingPasteSeq {
			share := files.pendingPasteShare
			files.pendingPasteSeq = 0
			// Committed under the lock, with the invariant checked explicitly: a
			// supply newer than the bound one that was queued or started
			// overwrites the remote clipboard, so the chord is refused rather
			// than pressed.
			active, ok := state.sessionByIDPointer(state.activeSessionID)
			if !overridden && result.request.seq >= files.latestSeq && result.err == nil && view.clipboard &&
				view.clipboardVersion == share && ok && active.desk == view && !state.appAccessBlocked() && state.desktopHoldsTheKeyboard() {
				view.pasteChord()
			}
		}
		if errors.Is(result.err, errPromiseGone) {
			if result.request.key == files.sentKey {
				files.sentKey = ""
			}
			continue
		}
		if errors.Is(result.err, desktop.ErrClipboardNotReady) && !result.request.explicit {
			files.sentKey = "" // the channel is still starting: offer again at the next sync
		}
		if result.err != nil {
			if result.request.promise != nil && !errors.Is(result.err, desktop.ErrClipboardNotReady) {
				files.sentKey = ""
			}
			if result.request.explicit {
				state.fileOpenNotice(nil, state.messages.Tools.DesktopFilesTitle, state.desktopFilesError(result.err, result.offer), components.ToastError)
			}
			continue
		}
		text := state.desktopFilesOffered(result.offer)
		if result.request.explicit {
			state.fileOpenNotice(nil, state.messages.Tools.DesktopFilesTitle, text, components.ToastSuccess)
		} else {
			state.status = text
		}
	}
}

// receivingFiles reports whether the session is saving files its remote copied,
// which a progress card shows.
func (view *desktopView) receivingFiles() bool {
	return view != nil && !view.ended && view.files.isReceiving
}

// pumpReceivingFiles reads how far the files the remote copied have been saved.
func (state *State) pumpReceivingFiles(view *desktopView, receiver desktop.FileReceiver) {
	progress, ok := receiver.ReceivingFiles()
	files := &view.files
	if ok == files.isReceiving && progress == files.receiving {
		return
	}
	files.receiving, files.isReceiving = progress, ok
	state.reportTransferProgress()
}

// declareDesktopReceiveCard is the progress card of files the remote copied
// that are being saved here, before they are put on this computer's clipboard.
func (state *State) declareDesktopReceiveCard(c ui.C, session *Session, slot int) {
	files := &session.desk.files
	progress := files.receiving
	state.declareProgressCard(c, slot, progressCard{
		title: state.messages.Tools.TransferReceiveTitle, address: session.Address, name: progress.Name,
		line: files.receiveText.format(progress.Done, progress.Size), fraction: progressFraction(progress.Done, progress.Size),
		cancel: hitDesktopReceiveCancelFor.At(int(session.ID)),
	})
}

// clickDesktopReceiveCancel is the cancel of that card: the files are not saved
// and this computer's clipboard keeps what it held.
func (state *State) clickDesktopReceiveCancel(id gfx.ID) bool {
	n, ok := id.In(hitDesktopReceiveCancelFor)
	if !ok || n <= 0 {
		return false
	}
	session, ok := state.sessionByIDPointer(uint32(n))
	if !ok || !session.desk.receivingFiles() {
		return true
	}
	if receiver, ok := session.desk.session.(desktop.FileReceiver); ok {
		receiver.CancelReceivingFiles()
	}
	session.desk.files.isReceiving = false
	state.status = state.messages.Tools.TransferCancelled
	state.reportTransferProgress()
	return true
}

// receiveDesktopFiles asks before the files the remote copied are put on this
// computer's clipboard. A failure to read the remote's files is reported without
// asking, since nothing would cross. Once allowed, the files stand for the
// clipboard from then on: the sync that offers the local clipboard to the remote
// must not send them back.
func (state *State) receiveDesktopFiles(view *desktopView, files desktop.ReceivedFiles) {
	if len(files.Paths) == 0 {
		if files.Err != nil {
			state.status = fmt.Sprintf(state.messages.Tools.DesktopFilesReceiveFailedFmt, files.Err)
		}
		return
	}
	if state.options.SetClipboardFiles == nil {
		return
	}
	version := view.clipboardVersion
	state.askDesktopClipboard(desktopClipboardPrompt{
		sessionID:    state.desktopViewSessionID(view),
		shareVersion: version,
		direction:    desktopClipboardIn,
		kind:         desktopClipboardFiles,
		description:  state.desktopClipboardDescription(desktopClipboardIn, desktopClipboardFiles, state.desktopViewAddress(view), files.Files+files.Folders),
		approve: func() {
			if !view.clipboard || view.ended || view.clipboardVersion != version {
				return
			}
			state.putReceivedDesktopFiles(view, files)
		},
	})
}

// putReceivedDesktopFiles is the allowed part of receiveDesktopFiles.
func (state *State) putReceivedDesktopFiles(view *desktopView, files desktop.ReceivedFiles) {
	m := state.messages.Tools
	if state.options.SetClipboardFiles == nil {
		return
	}
	previousKey := view.files.sentKey
	view.files.sentKey = filesKey(files.Paths)
	if err := state.options.SetClipboardFiles(files.Paths); err != nil {
		view.files.sentKey = previousKey
		state.status = fmt.Sprintf(m.DesktopFilesReceiveFailedFmt, err)
		return
	}
	view.files.dropped = false
	// Remember what the system clipboard now reports, not only the paths that
	// were put there: a platform may normalize them (a resolved symlink, for
	// one), and the next sync compares against that same report.
	view.files.sentKey = filesKey(files.Paths)
	if copied, err := state.options.ClipboardFiles(); err == nil && len(copied) > 0 {
		view.files.sentKey = filesKey(copied)
	}
	if text, err := state.options.ClipboardText(); err == nil {
		view.sentClip = text
	}
	text := fmt.Sprintf(m.DesktopFilesReceivedFmt, files.Files+files.Folders, formatBytes(int64(files.Bytes)))
	if files.Skipped > 0 {
		text += " " + fmt.Sprintf(m.DesktopFilesReceivedSkippedFmt, files.Skipped)
	}
	state.status = text
}

// clipboardFilePromises reports whether the system clipboard can hold files
// whose content is read when the user pastes them.
func (state *State) clipboardFilePromises() bool {
	if state.options.ClipboardFilePromises != nil {
		return state.options.ClipboardFilePromises()
	}
	return app.Supports(app.CapabilityClipboardFilePromise)
}

// pumpDesktopFileList takes the file list the remote system put on its
// clipboard and promises it to this computer's clipboard, so copying files in
// the remote session transfers nothing until they are pasted here. When the
// clipboard no longer holds that promise, the server's data is let go.
func (state *State) pumpDesktopFileList(view *desktopView, lister desktop.FileLister) {
	files := &view.files
	if version := files.promiseReleased.Swap(0); version != 0 && files.promised && version == files.promiseSeq {
		files.promised = false
		lister.ReleaseRemoteFileList(files.promiseVersion)
	}
	var list desktop.ClipboardFileList
	puller, pulls := view.session.(desktop.ClipboardPuller)
	if pulls {
		// The deferred list answers a pull by generation: a list that does not
		// belong to the allowed transfer is let go rather than read.
		var generation uint64
		var ok bool
		list, generation, ok = puller.RemoteFileListWithGeneration()
		if !ok {
			return
		}
		if generation == 0 || generation != view.filesPullVersion {
			// The list does not answer the pull that was allowed.
			lister.ReleaseRemoteFileList(list.Version)
			return
		}
		// The pull's generation stays bound until the promise or the download
		// fallback delivers, so its result stays attributable.
	} else {
		var ok bool
		list, ok = lister.RemoteFileList()
		if !ok {
			return
		}
	}
	if list.Err != nil {
		state.status = fmt.Sprintf(state.messages.Tools.DesktopFilesReceiveFailedFmt, list.Err)
		lister.ReleaseRemoteFileList(list.Version)
		return
	}
	if pulls {
		state.promiseDesktopFiles(view, lister, list)
		return
	}
	state.offerRemoteFileList(view, lister, list)
}

// offerRemoteFileList asks before the remote list is put on this computer's
// clipboard, whether as a promise or by downloading it there. A refusal lets the
// server's data go, since this side will not read it.
func (state *State) offerRemoteFileList(view *desktopView, lister desktop.FileLister, list desktop.ClipboardFileList) {
	version := view.clipboardVersion
	state.askDesktopClipboard(desktopClipboardPrompt{
		sessionID:    state.desktopViewSessionID(view),
		shareVersion: version,
		direction:    desktopClipboardIn,
		kind:         desktopClipboardFiles,
		description:  state.desktopClipboardDescription(desktopClipboardIn, desktopClipboardFiles, state.desktopViewAddress(view), len(list.Files)),
		approve: func() {
			if !view.clipboard || view.ended || view.clipboardVersion != version {
				lister.ReleaseRemoteFileList(list.Version)
				return
			}
			state.promiseDesktopFiles(view, lister, list)
		},
		decline: func() {
			lister.ReleaseRemoteFileList(list.Version)
		},
	})
}

// promiseDesktopFiles puts the remote list on the local clipboard as a promise.
// A tree the platform cannot describe (too many entries, a name the shell
// refuses) is downloaded instead, so the files still reach this computer.
func (state *State) promiseDesktopFiles(view *desktopView, lister desktop.FileLister, list desktop.ClipboardFileList) {
	promises, err := desktopFilePromises(lister, list.Version, list.Files)
	if err == nil {
		files := &view.files
		holder := state.promisedFileClipboard()
		seq := holder.nextSeq()
		var releasedNow atomic.Bool
		released := func() {
			releasedNow.Store(true)
			files.promiseReleased.Store(seq)
			holder.release(seq)
			if state.options.Invalidate != nil {
				state.options.Invalidate()
			}
		}
		if setErr := state.options.SetClipboardFilePromises(promises, released); setErr == nil {
			holder.install(seq, promises)
			if releasedNow.Load() {
				holder.release(seq)
			}
			files.promised, files.promiseVersion, files.promiseSeq = true, list.Version, seq
			key := promiseFilesKey(seq)
			files.sentKey, files.dropped = key, false
			view.sentClip, view.sentImage = "", imageDigest{}
			// The promise is the local clipboard now; the pull it came from is
			// done, unless it falls back to a download below.
			view.filesPullVersion = 0
			return
		} else {
			err = setErr
		}
	}
	if downloadErr := lister.DownloadRemoteFileList(list.Version, list.Generation); downloadErr != nil {
		state.status = fmt.Sprintf(state.messages.Tools.DesktopFilesReceiveFailedFmt, downloadErr)
	}
}

// desktopFilePromises turns the remote's flat list into the promise tree the
// clipboard takes: folders with their children, and each file opening the
// server's bytes a range at a time when a paste reads it.
func desktopFilePromises(lister desktop.FileLister, version uint64, entries []desktop.FileListing) ([]app.FilePromise, error) {
	if len(entries) > app.MaxDragFiles {
		return nil, fmt.Errorf("%d files and folders", len(entries))
	}
	type node struct {
		name     string
		index    int
		file     bool
		size     int64
		children map[string]*node
		order    []string
	}
	root := &node{index: -1, children: make(map[string]*node)}
	for index, entry := range entries {
		parts, ok := promiseNameParts(entry.Name)
		if !ok {
			return nil, fmt.Errorf("the remote name %q cannot be one", entry.Name)
		}
		current := root
		for _, part := range parts[:len(parts)-1] {
			child := current.children[part]
			if child == nil {
				child = &node{name: part, index: -1, children: make(map[string]*node)}
				current.children[part] = child
				current.order = append(current.order, part)
			}
			if child.file {
				return nil, fmt.Errorf("the remote name %q is inside a file", entry.Name)
			}
			current = child
		}
		name := parts[len(parts)-1]
		child := current.children[name]
		if child == nil {
			child = &node{name: name, index: -1, children: make(map[string]*node)}
			current.children[name] = child
			current.order = append(current.order, name)
		}
		if entry.Dir {
			if child.file {
				return nil, fmt.Errorf("the remote list names %q as a file and a folder", entry.Name)
			}
			continue
		}
		if child.file || len(child.order) > 0 {
			return nil, fmt.Errorf("the remote list names %q twice", entry.Name)
		}
		child.file, child.index, child.size = true, index, entry.Size
	}
	var build func(order []string, children map[string]*node) []app.FilePromise
	build = func(order []string, children map[string]*node) []app.FilePromise {
		out := make([]app.FilePromise, 0, len(order))
		for _, name := range order {
			child := children[name]
			if child.file {
				out = append(out, app.FilePromise{
					Name: child.name, Size: child.size,
					Open: remoteFileOpener(lister, version, child.index, child.size),
				})
				continue
			}
			kids := build(child.order, child.children)
			out = append(out, app.FilePromise{Name: child.name, Directory: true, List: func() ([]app.FilePromise, error) {
				return kids, nil
			}})
		}
		return out
	}
	return build(root.order, root.children), nil
}

// promiseNameParts splits a descriptor's relative name into the one path
// component per level the clipboard's promise tree takes, refusing anything
// that could name a place outside it.
func promiseNameParts(name string) ([]string, bool) {
	name = strings.ReplaceAll(name, `\`, "/")
	if name == "" || strings.HasPrefix(name, "/") || strings.IndexByte(name, 0) >= 0 {
		return nil, false
	}
	parts := strings.Split(name, "/")
	if len(parts) > 32 {
		return nil, false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, false
		}
	}
	return parts, true
}

// remoteFileOpener is a file promise's Open: it reads the server's bytes when a
// paste asks for them, not before.
func remoteFileOpener(lister desktop.FileLister, version uint64, index int, size int64) func() (io.ReadCloser, error) {
	return func() (io.ReadCloser, error) {
		return &remoteFileReader{lister: lister, version: version, index: index, size: size}, nil
	}
}

// remoteFileReader reads one promised file from the server a range at a time.
// The clipboard asks for it in buffers of its own size; each Read returns what
// one request carries, which a reader may do as long as it makes progress.
type remoteFileReader struct {
	lister  desktop.FileLister
	version uint64
	index   int
	size    int64
	offset  int64
}

// maxReadRange bounds one request: MS-RDPECLIP carries at most 64 KiB of a
// file per message, and Windows asks for no more.
const maxReadRange = 64 << 10

func (reader *remoteFileReader) Read(p []byte) (int, error) {
	if reader.offset >= reader.size {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	length := int64(len(p))
	if length > maxReadRange {
		length = maxReadRange
	}
	if remaining := reader.size - reader.offset; length > remaining {
		length = remaining
	}
	data, err := reader.lister.ReadRemoteFile(reader.version, reader.index, reader.offset, int(length))
	if err != nil {
		return 0, err
	}
	if len(data) == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	n := copy(p, data)
	reader.offset += int64(n)
	return n, nil
}

func (reader *remoteFileReader) Close() error { return nil }

// desktopFilesOffered tells what was put on the remote clipboard, and what was left out.
func (state *State) desktopFilesOffered(offer desktop.FileOffer) string {
	m := state.messages.Tools
	text := fmt.Sprintf(m.DesktopFilesOfferedFmt, offer.Files+offer.Folders, formatBytes(int64(offer.Bytes)))
	if offer.Skipped > 0 {
		text += " " + fmt.Sprintf(m.DesktopFilesSkippedFmt, offer.Skipped, offer.FirstSkipped)
	}
	return text
}

// desktopFilesError says why files could not be offered.
func (state *State) desktopFilesError(err error, offer desktop.FileOffer) string {
	m := state.messages.Tools
	switch {
	case errors.Is(err, desktop.ErrFilesUnsupported):
		return m.DesktopFilesUnsupported
	case errors.Is(err, desktop.ErrClipboardOff):
		return m.DesktopFilesClipboardOff
	case errors.Is(err, desktop.ErrClipboardNotReady):
		return m.DesktopFilesNotReady
	case errors.Is(err, desktop.ErrNothingToOffer):
		return m.DesktopFilesNothing
	case errors.Is(err, desktop.ErrTooManyFiles):
		return fmt.Sprintf(m.DesktopFilesTooManyFmt, desktop.MaxOfferFiles)
	case errors.Is(err, desktop.ErrPathTooLong):
		return fmt.Sprintf(m.DesktopFilesPathTooLongFmt, offer.FirstSkipped)
	}
	return fmt.Sprintf(m.DesktopFilesFailedFmt, err)
}

// desktopDropAt is the desktop a file dropped at a window point would be offered
// to, with the pane it fills: the picture of a session that is showing.
func (state *State) desktopDropAt(x, y float32) (*Session, gfx.Rect, bool) {
	session, bounds, ok := state.paneAt(x, y)
	if !ok || session.desk == nil || session.desk.ended {
		return nil, gfx.Rect{}, false
	}
	return session, bounds, true
}
