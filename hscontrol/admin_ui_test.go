package hscontrol

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	apiv0 "github.com/juanfont/headscale/hscontrol/api/headscale/v0"
	"github.com/juanfont/headscale/hscontrol/config"
	"github.com/juanfont/headscale/hscontrol/templates"
	"github.com/juanfont/headscale/hscontrol/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"tailscale.com/types/key"
)

const adminUISecret = "this-must-never-be-served"

func writeAdminUIFixture(t *testing.T) string {
	t.Helper()

	parent := t.TempDir()
	dir := filepath.Join(parent, "admin")
	files := map[string]string{
		"index.html":                  "<html>home</html>",
		"users/index.html":            "<html>users</html>",
		"_app/immutable/entry/app.js": "console.log(1)",
		// index.html is a directory here, not a page.
		"nested/index.html/listed.txt": "x",
	}

	for name, content := range files {
		p := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
	}

	// A sibling of the UI root that must never be reachable.
	require.NoError(
		t,
		os.WriteFile(filepath.Join(parent, "secret.key"), []byte(adminUISecret), 0o600),
	)

	// A symlink escaping the root must not be followed.
	require.NoError(
		t,
		os.Symlink(filepath.Join(parent, "secret.key"), filepath.Join(dir, "leak.key")),
	)
	require.NoError(
		t,
		os.Symlink("../secret.key", filepath.Join(dir, "leak-rel.key")),
	)
	// A symlink within the root is fine.
	require.NoError(t, os.Symlink("index.html", filepath.Join(dir, "alias.html")))

	return dir
}

// newAdminUITestRouter builds the router with the UI from dir, or without
// one when dir is "", and the real Headscale API, which checks its key.
func newAdminUITestRouter(t *testing.T, dir string) http.Handler {
	t.Helper()

	noise := key.NewMachine()
	app := &Headscale{
		cfg:             &types.Config{AdminUI: types.AdminUIConfig{Path: dir}},
		authProvider:    NewAuthProviderWeb("https://headscale.example.com"),
		noisePrivateKey: &noise,
	}

	if dir != "" {
		var err error

		app.adminUI, err = newAdminUI(dir)
		require.NoError(t, err)
		t.Cleanup(app.closeAdminUI)
	}

	// Stands in for the legacy and the Tailscale API.
	teapot := http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) },
	)

	return app.createRouter(teapot, teapot, apiv0.Handler(apiv0.Backend{}))
}

func TestAdminUIRoutes(t *testing.T) {
	router := newAdminUITestRouter(t, writeAdminUIFixture(t))

	tests := []struct {
		name       string
		method     string
		host       string
		target     string
		wantStatus int
		wantBody   string
		wantHeader map[string]string
	}{
		{
			name:       "prefix redirects",
			target:     "/admin",
			wantStatus: http.StatusMovedPermanently,
		},
		{
			name:       "index",
			target:     "/admin/",
			wantStatus: http.StatusOK,
			wantBody:   "<html>home</html>",
			wantHeader: map[string]string{
				"Cache-Control":          "no-store",
				"X-Frame-Options":        "DENY",
				"X-Content-Type-Options": "nosniff",
			},
		},
		{
			name:       "route page",
			target:     "/admin/users/",
			wantStatus: http.StatusOK,
			wantBody:   "<html>users</html>",
		},
		{
			name:       "route without slash redirects",
			target:     "/admin/users",
			wantStatus: http.StatusMovedPermanently,
		},
		{
			name:       "hashed asset not stored",
			target:     "/admin/_app/immutable/entry/app.js",
			wantStatus: http.StatusOK,
			wantHeader: map[string]string{"Cache-Control": "no-store"},
		},
		{
			name:       "no directory listing",
			target:     "/admin/_app/",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "no listing when index.html is a directory",
			target:     "/admin/nested/",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "missing file",
			target:     "/admin/nope.js",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "head allowed",
			method:     http.MethodHead,
			target:     "/admin/",
			wantStatus: http.StatusOK,
		},
		{
			name:       "post rejected",
			method:     http.MethodPost,
			target:     "/admin/",
			wantStatus: http.StatusMethodNotAllowed,
		},
		{
			name:       "post to prefix rejected",
			method:     http.MethodPost,
			target:     "/admin",
			wantStatus: http.StatusMethodNotAllowed,
		},
		{
			name:       "put to missing file rejected",
			method:     http.MethodPut,
			target:     "/admin/nope.js",
			wantStatus: http.StatusMethodNotAllowed,
		},

		// path escapes: indistinguishable from a missing file
		{
			name:       "no traversal",
			target:     "/admin/../secret.key",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "no encoded traversal",
			target:     "/admin/%2e%2e/secret.key",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "no double-encoded traversal",
			target:     "/admin/%252e%252e/secret.key",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "no traversal via double slash",
			target:     "/admin//../secret.key",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "no traversal via backslash",
			target:     "/admin/..%5csecret.key",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "no absolute symlink escape",
			target:     "/admin/leak.key",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "no relative symlink escape",
			target:     "/admin/leak-rel.key",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "symlink inside root served",
			target:     "/admin/alias.html",
			wantStatus: http.StatusOK,
			wantBody:   "<html>home</html>",
		},

		// Served to any client, only the API needs a key.
		{
			name:       "remote host served",
			host:       "headscale.example.com",
			target:     "/admin/",
			wantStatus: http.StatusOK,
		},
		{
			name:       "api still requires key",
			target:     apiv0.Prefix + "/users",
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			method := tt.method
			if method == "" {
				method = http.MethodGet
			}

			req := httptest.NewRequestWithContext(t.Context(), method, tt.target, nil)
			if tt.host != "" {
				req.Host = tt.host
			}

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.NotContains(t, rec.Body.String(), adminUISecret)

			if tt.wantBody != "" {
				assert.Equal(t, tt.wantBody, rec.Body.String())
			}

			for k, v := range tt.wantHeader {
				assert.Equal(t, v, rec.Header().Get(k), k)
			}
		})
	}
}

// Without the UI, /admin is the device-approval page `tailscale up` links
// to, and nothing is served below it.
func TestAdminUIDisabled(t *testing.T) {
	router := newAdminUITestRouter(t, "")

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/admin", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, templates.DeviceApproval().Render(), rec.Body.String())

	for _, target := range []string{"/admin/", "/admin/users/"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusNotFound, rec.Code, target)
	}
}

// newAdminUIForTest is newAdminUI with the result closed at test end.
func newAdminUIForTest(t *testing.T, dir string) error {
	t.Helper()

	ui, err := newAdminUI(dir)
	if err == nil {
		t.Cleanup(func() { ui.Close() })
	}

	return err
}

// A directory that cannot serve the UI fails startup instead of serving 404s.
func TestNewAdminUI(t *testing.T) {
	uiDir := t.TempDir()
	require.NoError(
		t,
		os.WriteFile(filepath.Join(uiDir, "index.html"), []byte("<html></html>"), 0o600),
	)

	emptyDir := t.TempDir()

	indexIsDir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(indexIsDir, "index.html"), 0o750))

	pathIsFile := filepath.Join(t.TempDir(), "admin")
	require.NoError(t, os.WriteFile(pathIsFile, []byte("not a dir"), 0o600))

	// index.html symlinks: one staying inside the root, one escaping it.
	parent := t.TempDir()
	require.NoError(
		t,
		os.WriteFile(
			filepath.Join(parent, "outside.html"),
			[]byte("<html></html>"),
			0o600,
		),
	)

	linkInside := filepath.Join(parent, "inside")
	require.NoError(
		t,
		os.Mkdir(linkInside, 0o750),
	)
	require.NoError(
		t,
		os.WriteFile(
			filepath.Join(linkInside, "real.html"),
			[]byte("<html></html>"),
			0o600,
		),
	)
	require.NoError(
		t,
		os.Symlink("real.html", filepath.Join(linkInside, "index.html")),
	)

	linkEscapes := filepath.Join(parent, "escapes")
	require.NoError(
		t,
		os.Mkdir(linkEscapes, 0o750),
	)
	require.NoError(
		t,
		os.Symlink("../outside.html", filepath.Join(linkEscapes, "index.html")),
	)

	tests := []struct {
		name    string
		dir     string
		wantErr error
	}{
		{
			name: "valid",
			dir:  uiDir,
		},
		{
			name:    "no index.html",
			dir:     emptyDir,
			wantErr: config.ErrAdminUINoIndex,
		},
		{
			name:    "index.html is a dir",
			dir:     indexIsDir,
			wantErr: config.ErrAdminUIIndexNotRegular,
		},
		{
			name:    "missing dir",
			dir:     filepath.Join(emptyDir, "nope"),
			wantErr: config.ErrAdminUIDir,
		},
		{
			name:    "path is a file",
			dir:     pathIsFile,
			wantErr: config.ErrAdminUIDir,
		},
		{
			name: "index.html symlink inside root",
			dir:  linkInside,
		},
		{
			name:    "index.html symlink escaping root",
			dir:     linkEscapes,
			wantErr: config.ErrAdminUINoIndex,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := newAdminUIForTest(t, tt.dir)
			if tt.wantErr == nil {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, tt.wantErr)
			}
		})
	}
}

// http.FileServer lists a directory whenever its own open of index.html fails,
// e.g. if the file is removed mid-request. Directory handles must refuse to
// list regardless.
func TestAdminUIDirectoryHandleCannotList(t *testing.T) {
	root, err := os.OpenRoot(writeAdminUIFixture(t))
	require.NoError(t, err)
	t.Cleanup(func() { root.Close() })

	dir, err := noListingFS{root.FS()}.Open("/")
	require.NoError(t, err)

	defer dir.Close()

	// -1 is every entry, as http.FileServer asks for a listing.
	entries, err := dir.Readdir(-1)
	require.Error(t, err)
	assert.Empty(t, entries)
}
