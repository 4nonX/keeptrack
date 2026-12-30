package extension

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestUnpackedHasAFolderPerVersion(t *testing.T) {
	data, err := Unpacked()
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := files.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct{ Version string }
	if err := json.Unmarshal(raw, &manifest); err != nil || manifest.Version == "" {
		t.Fatal(manifest, err)
	}
	folder := "keeptrack-extension-" + manifest.Version + "/"
	if len(zr.File) == 0 {
		t.Fatal("empty archive")
	}
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, folder) {
			t.Errorf("%s is not in %s", f.Name, folder)
		}
	}
}
