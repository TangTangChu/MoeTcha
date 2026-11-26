//go:build !webassets

package editorweb

import "io/fs"

func assets() (fs.FS, error) {
	return nil, ErrNotBuilt
}
