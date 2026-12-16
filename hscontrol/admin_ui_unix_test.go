//go:build unix

package hscontrol

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/juanfont/headscale/hscontrol/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewAdminUIRejectsFIFO(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, syscall.Mkfifo(filepath.Join(dir, "index.html"), 0o600))

	assert.ErrorIs(t, newAdminUIForTest(t, dir), config.ErrAdminUIIndexNotRegular)
}

// A FIFO in the UI, requested directly or as a directory's index.html, is a
// 404. Opening one would block the request until a writer appeared.
func TestAdminUIRequestFIFO(t *testing.T) {
	dir := writeAdminUIFixture(t)
	require.NoError(t, syscall.Mkfifo(filepath.Join(dir, "pipe.js"), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "piped"), 0o750))
	require.NoError(t, syscall.Mkfifo(filepath.Join(dir, "piped", "index.html"), 0o600))

	router := newAdminUITestRouter(t, dir)

	for _, target := range []string{"/admin/pipe.js", "/admin/piped/"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusNotFound, rec.Code, target)
	}
}

// A build copied in with restrictive permissions stats fine but cannot be
// served, so it must fail at startup rather than 404 every request.
func TestNewAdminUIRejectsUnreadableIndex(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses file permissions")
	}

	dir := t.TempDir()
	require.NoError(
		t,
		os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0o000),
	)

	err := newAdminUIForTest(t, dir)
	require.ErrorIs(t, err, config.ErrAdminUIIndexUnreadable)
	assert.ErrorIs(t, err, os.ErrPermission)
}
