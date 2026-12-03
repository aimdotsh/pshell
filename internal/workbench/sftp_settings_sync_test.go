package workbench

import "testing"

// The file panel's display choices are shared like the other settings: a
// computer that changes how the transfer panes lay out, open and list files
// changes it everywhere. Paths stay with the computer they name.
func TestFilePanelDisplayChoicesRestoreFromBackup(t *testing.T) {
	source, _, _ := backupTestState(t)
	source.sftpWindowOrder = sftpRemoteLeft
	source.sftpOpenMode = sftpOpenTab
	source.sftpDirectoryTree = true
	source.sftpColumns.setEnabled(sftpColumnModified, false)
	source.sftpDownloadDirectory = t.TempDir()
	source.save()

	target, _, _ := backupTestState(t)
	targetDirectory := t.TempDir()
	target.sftpDownloadDirectory = targetDirectory
	target.save()
	restoreTestBackup(t, target, source)

	if target.sftpWindowOrder != sftpRemoteLeft || target.sftpOpenMode != sftpOpenTab || !target.sftpDirectoryTree {
		t.Fatalf("file panel choices did not reach the other computer: order %v, open %v, tree %v",
			target.sftpWindowOrder, target.sftpOpenMode, target.sftpDirectoryTree)
	}
	if target.sftpColumns.enabled(sftpColumnModified) {
		t.Fatal("the file list's column choice did not reach the other computer")
	}
	if target.sftpDownloadDirectory != targetDirectory {
		t.Fatalf("a download folder named by another computer replaced this one: %q", target.sftpDownloadDirectory)
	}
}
