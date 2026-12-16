package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/juanfont/headscale/hscontrol/types"
	"github.com/stretchr/testify/require"
)

// adminUIFile is the admin_ui.path entry `headscale check all` checks for
// path, resolved against dir, or nil when it lists none.
func adminUIFile(t *testing.T, dir, path string) *File {
	t.Helper()

	// Sets nothing else, so admin_ui.path is the only file named.
	files := Files(
		&types.Config{ConfigDir: dir, AdminUI: types.AdminUIConfig{Path: path}},
	)
	if len(files) == 0 {
		return nil
	}

	require.Len(t, files, 1)
	require.Equal(t, "admin_ui.path", files[0].Key)

	return &files[0]
}

// admin_ui.path is listed for `headscale check all` only when set, resolved
// against the configuration's directory, and fails the check when the
// server would refuse to start.
func TestFilesAdminUI(t *testing.T) {
	// ConfigDir stands in for the loader, which sets it to the config
	// file's directory. TestConfigDirRelativePaths covers the loader.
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
			0o600,
		),
	)
	require.NoError(
		t,
		os.Mkdir(filepath.Join(dir, "empty"), 0o750),
	)

	tests := []struct {
		name     string
		path     string
		wantPath string // "" is not listed
		wantErr  error
	}{
		{name: "disabled"},
		{
			name:     "relative",
			path:     "admin",
			wantPath: filepath.Join(dir, "admin"),
		},
		{
			name:     "absolute",
			path:     filepath.Join(dir, "admin"),
			wantPath: filepath.Join(dir, "admin"),
		},
		{
			name:     "missing dir",
			path:     "missing",
			wantPath: filepath.Join(dir, "missing"),
			wantErr:  ErrAdminUIDir,
		},
		{
			name:     "no index.html",
			path:     "empty",
			wantPath: filepath.Join(dir, "empty"),
			wantErr:  ErrAdminUINoIndex,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := adminUIFile(t, dir, tt.path)

			if tt.wantPath == "" {
				require.Nil(t, f)

				return
			}

			require.NotNil(t, f)
			require.Equal(t, tt.wantPath, f.Path)
			require.ErrorIs(t, f.Check(), tt.wantErr)
		})
	}
}
