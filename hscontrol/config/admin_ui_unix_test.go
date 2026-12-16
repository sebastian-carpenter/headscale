//go:build unix

package config

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An index.html the server cannot read fails `headscale check all`, which
// the NixOS module runs before a switch restarts headscale.
func TestFilesAdminUIUnreadableIndex(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses file permissions")
	}

	dir := t.TempDir()
	require.NoError(
		t,
		os.Mkdir(filepath.Join(dir, "admin"), 0o750),
	)
	require.NoError(
		t,
		os.WriteFile(
			filepath.Join(dir, "admin", "index.html"),
			[]byte("<html></html>"),
			0o000,
		),
	)

	f := adminUIFile(t, dir, "admin")
	require.NotNil(t, f)

	err := f.Check()
	require.ErrorIs(t, err, ErrAdminUIIndexUnreadable)
	assert.ErrorIs(t, err, os.ErrPermission)
}

// A FIFO as admin_ui.path is refused, not opened: opening one with no
// writer would block startup and `headscale check all`.
func TestOpenAdminUIRootRejectsFIFO(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "admin")
	require.NoError(t, syscall.Mkfifo(fifo, 0o600))

	done := make(chan error, 1)

	go func() {
		root, err := OpenAdminUIRoot(fifo)
		if err == nil {
			root.Close()
		}

		done <- err
	}()

	select {
	case err := <-done:
		require.ErrorIs(t, err, ErrAdminUIDir)
	case <-time.After(5 * time.Second):
		t.Fatal("OpenAdminUIRoot blocked opening a FIFO")
	}
}
