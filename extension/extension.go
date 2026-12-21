// Package extension holds the browser extension, so the server can hand it out.
package extension

import (
	"archive/zip"
	"bytes"
	"embed"
	"io/fs"
)

//go:embed *.js *.html *.css *.json icons
var files embed.FS

// Zip packs the extension into one download. The folder, which may be empty,
// goes in front of every file: browsers that install the archive itself expect none.
func Zip(folder string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err := fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := files.ReadFile(path)
		if err != nil {
			return err
		}
		w, err := zw.Create(folder + path)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
