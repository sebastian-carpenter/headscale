package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
)

var (
	ErrAdminUIDir             = errors.New("cannot open as a directory")
	ErrAdminUINoIndex         = errors.New("no index.html")
	ErrAdminUIIndexNotRegular = errors.New("index.html is not a regular file")
	ErrAdminUIIndexUnreadable = errors.New("cannot read index.html")
)

// OpenAdminUIRoot opens dir as a root for the filesystem and verifies the
// top-level index.html can be served.
// The caller must Close the returned root.
func OpenAdminUIRoot(dir string) (*os.Root, error) {
	// os.OpenRoot checks for a directory only after opening, and opening a
	// FIFO would block so Stat before Open.
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAdminUIDir, err)
	}

	if !info.IsDir() {
		return nil, fmt.Errorf(
			"%w: %s is not a directory (%s)",
			ErrAdminUIDir,
			dir,
			info.Mode().Type(),
		)
	}

	// os.Root accepts a path only if it is contained inside dir.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAdminUIDir, err)
	}

	err = CheckAdminUIIndex(root.FS(), ".")
	if err != nil {
		root.Close()
		return nil, fmt.Errorf("%s: %w", dir, err)
	}

	return root, nil
}

// CheckAdminUIIndex returns nil on success. This means the index exists and
// is a regular, readable file.
func CheckAdminUIIndex(files fs.FS, dir string) error {
	name := path.Join(".", dir, "index.html")

	// Opening a FIFO would block so Stat before Open.
	info, err := fs.Stat(files, name)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAdminUINoIndex, err)
	}

	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w (%s)", ErrAdminUIIndexNotRegular, info.Mode().Type())
	}

	index, err := files.Open(name)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAdminUIIndexUnreadable, err)
	}

	return index.Close()
}
