package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const tempPrefix = ".lan-share-upload-"

type storage struct{ dir string }

type storedFile struct {
	name string
	info os.FileInfo
}

func newStorage(dir string) (storage, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return storage{}, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return storage{}, err
	}
	if !info.IsDir() {
		return storage{}, errors.New("shared directory must be a real directory, not a symlink")
	}
	return storage{dir}, nil
}

func safeName(s string) bool {
	return s != "" && len(s) <= 255 && utf8.ValidString(s) && !strings.HasPrefix(s, ".") && !strings.ContainsAny(s, "/\\\x00\r\n")
}

func (s storage) list() ([]storedFile, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	files := make([]storedFile, 0, len(entries))
	for _, e := range entries {
		if !safeName(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, storedFile{e.Name(), info})
	}
	return files, nil
}

func (s storage) open(name string) (*os.File, os.FileInfo, error) {
	if !safeName(name) {
		return nil, nil, os.ErrNotExist
	}
	p := filepath.Join(s.dir, name)
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, os.ErrNotExist
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, nil, err
	}
	actual, err := f.Stat()
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(info, actual) {
		f.Close()
		return nil, nil, os.ErrNotExist
	}
	return f, actual, nil
}

// save publishes only complete files and never overwrites existing entries.
// A hard link provides an atomic, no-replace operation on local filesystems.
func (s storage) save(name string, src io.Reader) (string, error) {
	if !safeName(name) {
		return "", errors.New("invalid filename")
	}
	f, err := os.CreateTemp(s.dir, tempPrefix)
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	_, copyErr := io.Copy(f, src)
	closeErr := f.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 0; i < 10000; i++ {
		candidate := name
		if i > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		if len(candidate) > 255 {
			return "", errors.New("filename too long for duplicate")
		}
		err = os.Link(tmp, filepath.Join(s.dir, candidate))
		if err == nil {
			return candidate, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("too many duplicate files")
}
