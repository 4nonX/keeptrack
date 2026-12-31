// Package extension holds the browser extension, so the server can hand it out.
package extension

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
)

//go:embed *.js *.html *.css *.json icons languages
var files embed.FS

// Unpacked packs the extension for "Load unpacked", in a folder that is named after its version.
// Chromium remembers an unpacked extension by its folder. Versions before 2.0 had another identity, so
// one of them replaced in its own folder leaves a record behind that keeps the new one from starting with the browser.
func Unpacked(server string) ([]byte, error) {
	data, err := files.ReadFile("manifest.json")
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	if manifest.Version == "" {
		return nil, errors.New("the extension's manifest has no version")
	}
	return Zip("keeptrack-extension-"+manifest.Version+"/", server)
}

// Zip packs the extension into one download. The folder, which may be empty,
// goes in front of every file: browsers that install the archive itself expect none.
// The server is the address it was downloaded from, where "Connect" leads.
func Zip(folder, server string) ([]byte, error) {
	home, err := json.Marshal(map[string]string{"server": server})
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err = fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := files.ReadFile(path)
		if err != nil {
			return err
		}
		if path == "home.json" {
			data = home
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
