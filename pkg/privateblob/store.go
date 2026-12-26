// Package privateblob stores opaque, owner-scoped payloads outside the web root.
package privateblob

import (
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type Store struct{ Dir string }

var validKey = regexp.MustCompile("^[a-zA-Z0-9]+-[0-9a-f]{64}$")

func (s Store) directory(owner int) (string, error) {
	if s.Dir == "" || !filepath.IsAbs(s.Dir) || owner < 0 {
		return "", errors.New("private blob storage requires an absolute path and a valid owner")
	}
	return filepath.Join(s.Dir, strconv.Itoa(owner)), nil
}

// Keys are unique per row. A deletion cannot remove another row's copy.
func (s Store) Put(owner int, data []byte) (string, error) {
	dir, err := s.directory(owner)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, "*.part")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	w, err := gzip.NewWriterLevel(tmp, gzip.BestSpeed)
	if err == nil {
		_, err = w.Write(data)
		err = errors.Join(err, w.Close(), tmp.Sync())
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return "", err
	}
	key := fmt.Sprintf("%s-%x", strings.ReplaceAll(uuid.NewString(), "-", ""), sha256.Sum256(data))
	if err = os.Rename(tmp.Name(), filepath.Join(dir, key)); err != nil {
		return "", err
	}
	return key, nil
}

func (s Store) Get(owner int, key string, size int64) ([]byte, error) {
	dir, err := s.directory(owner)
	if err != nil {
		return nil, err
	}
	if !validKey.MatchString(key) || size < 0 || size >= 1<<40 {
		return nil, errors.New("invalid private blob reference")
	}
	f, err := os.Open(filepath.Join(dir, key))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, size+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != size || fmt.Sprintf("%x", sha256.Sum256(data)) != key[len(key)-64:] {
		return nil, errors.New("private blob integrity check failed")
	}
	return data, nil
}

func (s Store) Delete(owner int, key string) error {
	if key == "" {
		return nil
	}
	dir, err := s.directory(owner)
	if err != nil {
		return err
	}
	if !validKey.MatchString(key) {
		return errors.New("invalid private blob reference")
	}
	err = os.Remove(filepath.Join(dir, key))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
