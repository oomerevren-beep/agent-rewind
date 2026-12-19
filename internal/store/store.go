// Package store implements a content-addressable blob store:
// each unique file content is stored once, addressed by its SHA-256.
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Store keeps blobs under Dir/<first2>/<hash>.
type Store struct {
	Dir string
}

func New(dir string) *Store { return &Store{Dir: dir} }

// ValidHash reports whether h is a SHA-256 hex digest (64 lowercase hex chars).
func ValidHash(h string) bool {
	if len(h) != 64 {
		return false
	}
	for _, c := range h {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (s *Store) blobPath(hash string) string {
	return filepath.Join(s.Dir, hash[:2], hash)
}

// Has reports whether the blob exists.
func (s *Store) Has(hash string) bool {
	if !ValidHash(hash) {
		return false
	}
	_, err := os.Stat(s.blobPath(hash))
	return err == nil
}

// Put stores data and returns its hash. Identical data is stored once.
func (s *Store) Put(data []byte) (string, error) {
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if s.Has(hash) {
		return hash, nil
	}
	dest := s.blobPath(hash)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".tmp-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		if s.Has(hash) {
			return hash, nil // lost a race with an identical put
		}
		return "", err
	}
	return hash, nil
}

// PutFile streams a file into the store and returns its hash.
//
// Fast path first: hash the file without writing anything. Steady-state
// polling re-captures mostly unchanged files whose blobs already exist,
// and spooling those through a temp file (create + copy + close + delete,
// per file per capture) was the dominant cost for many-small trees. On a
// miss, the file is spool-copied while hashing — a single pass over the
// copied stream, stored under THAT pass's hash — so the returned hash
// always matches the bytes actually stored, even if a concurrent writer
// changed the file between the two passes. (Copying in pass two under
// the FIRST pass's hash would store bytes under a wrong address; the
// spool pass exists to avoid exactly that.)
func (s *Store) PutFile(path string) (string, error) {
	if hash, err := HashFile(path); err == nil && s.Has(hash) {
		return hash, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(s.Dir, ".put-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), f); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	hash := hex.EncodeToString(h.Sum(nil))
	dest := s.blobPath(hash)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	if s.Has(hash) {
		return hash, nil
	}
	if err := os.Rename(tmpName, dest); err != nil {
		if s.Has(hash) {
			return hash, nil
		}
		return "", fmt.Errorf("placing blob %s: %w", hash, err)
	}
	return hash, nil
}

// Get returns the blob content for hash.
func (s *Store) Get(hash string) ([]byte, error) {
	if !ValidHash(hash) {
		return nil, fmt.Errorf("invalid blob hash %q", hash)
	}
	b, err := os.ReadFile(s.blobPath(hash))
	if err != nil {
		return nil, fmt.Errorf("blob %s: %w", hash[:12]+"…", err)
	}
	return b, nil
}

// Verify recomputes a blob's hash and checks it matches its address.
func (s *Store) Verify(hash string) error {
	b, err := s.Get(hash)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != hash {
		return fmt.Errorf("blob %s is corrupt (content hash mismatch)", hash[:12]+"…")
	}
	return nil
}

// HashFile computes the SHA-256 of a file without storing it.
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
