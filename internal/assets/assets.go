// Package assets ships the geodata files the embedded kernel needs so rule
// sets such as geosite:cn and geoip:cn work offline.
package assets

import (
	"embed"
	"os"
	"path/filepath"
)

//go:embed data/GeoSite.dat data/geoip.metadb
var data embed.FS

// File pairs an asset name with the path inside the embedded FS.
type File struct {
	Name string
	Path string
}

// Files lists the bundled geodata files. Names match what mihomo looks for
// in its home directory (case-insensitively).
var Files = []File{
	{Name: "GeoSite.dat", Path: "data/GeoSite.dat"},
	{Name: "geoip.metadb", Path: "data/geoip.metadb"},
}

// Ensure writes the bundled geodata files into dir unless a file of the
// same size is already there. It reports whether anything was written.
func Ensure(dir string) (bool, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	wrote := false
	for _, f := range Files {
		want, err := data.ReadFile(f.Path)
		if err != nil {
			return wrote, err
		}
		dst := filepath.Join(dir, f.Name)
		if st, err := os.Stat(dst); err == nil && st.Size() == int64(len(want)) {
			continue
		}
		tmp := dst + ".tmp"
		if err := os.WriteFile(tmp, want, 0o600); err != nil {
			return wrote, err
		}
		if err := os.Rename(tmp, dst); err != nil {
			_ = os.Remove(tmp)
			return wrote, err
		}
		wrote = true
	}
	return wrote, nil
}

// Available reports whether every bundled file is present in dir with the
// expected size.
func Available(dir string) bool {
	for _, f := range Files {
		want, err := data.ReadFile(f.Path)
		if err != nil {
			return false
		}
		st, err := os.Stat(filepath.Join(dir, f.Name))
		if err != nil || st.Size() != int64(len(want)) {
			return false
		}
	}
	return true
}
