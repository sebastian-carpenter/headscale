package hscontrol

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"

	"github.com/juanfont/headscale/hscontrol/config"
	"github.com/juanfont/headscale/hscontrol/types"
	"github.com/juanfont/headscale/hscontrol/util/zlog/zf"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

var errAdminUINotServable = errors.New("not a regular file or directory")

// adminUI serves the admin UI build from a directory. root restricts every path
// to that directory and files is the HTTP handler serving from it.
type adminUI struct {
	root  *os.Root
	files http.Handler
}

// openAdminUI sets h.adminUI from admin_ui.path, resolved against the
// configuration's directory. It leaves h.adminUI nil when the path is empty.
func (h *Headscale) openAdminUI() error {
	dir := h.cfg.AbsPath(h.cfg.AdminUI.Path)
	if dir == "" {
		return nil
	}

	ui, err := newAdminUI(dir)
	if err != nil {
		return fmt.Errorf("admin_ui.path: %w", err)
	}

	h.adminUI = ui

	return nil
}

// newAdminUI opens dir as a root for the filesystem and verifies the top-level
// index.html can be served.
// The returned adminUI must be closed by the caller.
func newAdminUI(dir string) (*adminUI, error) {
	// The same check `headscale check all` runs. In addition to the os.Root
	// guarantees, net/http will also clean requested paths before access.
	root, err := config.OpenAdminUIRoot(dir)
	if err != nil {
		return nil, err
	}

	return &adminUI{
		root: root,
		files: http.StripPrefix(
			types.AdminUIPrefix,
			http.FileServer(noListingFS{root.FS()}),
		),
	}, nil
}

func (a *adminUI) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	// A new build of the web UI may have an unmodified date (even though the
	// content has changed). Never store so there are no caching issues.
	w.Header().Set("Cache-Control", "no-store")
	a.files.ServeHTTP(w, req)
}

// Close releases the directory. Requests served after it fail with 404.
func (a *adminUI) Close() error {
	return a.root.Close()
}

// noListingFS hides directories that have no index.html, returning 404 instead
// of a directory listing.
// Every open failure becomes fs.ErrNotExist rather than a probeable error code.
type noListingFS struct {
	fs fs.FS
}

func (n noListingFS) Open(name string) (http.File, error) {
	// Opening a FIFO would block so Stat before Open.
	info, err := fs.Stat(n.fs, path.Join(".", name))
	if err != nil {
		logNotServed(err, name, "admin UI: not serving")
		return nil, fs.ErrNotExist
	}

	switch {
	case info.Mode().IsRegular():
	case info.IsDir():
		err = config.CheckAdminUIIndex(n.fs, name)
		if err != nil {
			logNotServed(err, name, "admin UI: not serving directory")
			return nil, fs.ErrNotExist
		}
	default: // FIFO, device, socket
		logNotServed(
			fmt.Errorf("%w (%s)", errAdminUINotServable, info.Mode().Type()),
			name,
			"admin UI: not serving",
		)

		return nil, fs.ErrNotExist
	}

	f, err := http.FS(n.fs).Open(name)
	if err != nil {
		logNotServed(err, name, "admin UI: not serving")
		return nil, fs.ErrNotExist
	}

	if info.IsDir() {
		return noListingDir{f}, nil
	}

	return f, nil
}

// noListingDir is a directory handle that refuses to list its entries.
type noListingDir struct {
	http.File
}

// Readdir returns an error instead of listing the directory contents.
func (noListingDir) Readdir(int) ([]fs.FileInfo, error) {
	return nil, fs.ErrPermission
}

// logNotServed records why a file was hidden from the client.
// A permission error is logged as Warn since it may be a misconfiguration.
// Anything else stays at Debug to prevent log spam.
func logNotServed(err error, name, msg string) {
	level := zerolog.DebugLevel
	if errors.Is(err, fs.ErrPermission) {
		level = zerolog.WarnLevel
	}

	log.WithLevel(level).
		Str(zerolog.ErrorFieldName, clipForLog(types.HideSecrets(err.Error()))).
		Str(zf.Path, clipForLog(types.HideSecrets(name))).
		Msg(msg)
}
