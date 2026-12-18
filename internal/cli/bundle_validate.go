package cli

import (
	"fmt"
	"io"
	"slices"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
	"github.com/oomerevren-beep/agent-rewind/internal/snapshot"
	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

// copyLimited copies at most limit+1 bytes and reports overflow as an error,
// so an oversized entry is detected without unbounded memory use.
func copyLimited(dst io.Writer, src io.Reader, limit int64, what string) (int64, error) {
	n, err := io.Copy(dst, io.LimitReader(src, limit+1))
	if err != nil {
		return n, err
	}
	if n > limit {
		return n, fmt.Errorf("%s exceeds limit of %d bytes", what, limit)
	}
	return n, nil
}

func manifestsEqual(a, b snapshot.Manifest) bool {
	if len(a.Files) != len(b.Files) || !slices.Equal(a.Ignored, b.Ignored) || !slices.Equal(a.Preserve, b.Preserve) {
		return false
	}
	for p, ea := range a.Files {
		eb, ok := b.Files[p]
		if !ok || ea != eb {
			return false
		}
	}
	return true
}

func validateManifest(m snapshot.Manifest, where string, patterns []string) error {
	if err := snapshot.ValidateIgnorePatterns(m.Ignored); err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	if err := snapshot.ValidatePreservePatterns(m.Preserve); err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	if err := snapshot.ValidateManifestShape(m); err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	for p, en := range m.Files {
		if err := snapshot.ValidatePath(p); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		if snapshot.IsIgnoredPath(p, patterns) {
			return fmt.Errorf("%s: path %q is ignored by the local .gitignore/.rewindignore", where, p)
		}
		if snapshot.IsIgnoredPath(p, append(m.Ignored, m.Preserve...)) {
			return fmt.Errorf("%s: path %q is both included and marked for preservation", where, p)
		}
		if !store.ValidHash(en.Hash) {
			return fmt.Errorf("%s: invalid blob hash for %q", where, p)
		}
	}
	return nil
}

// validateStepChangePaths checks the human-facing Added/Modified/Deleted
// path lists carried by a step record. They never drive a restore, but
// they are displayed by show/timeline and must not smuggle unsafe or
// control-character paths into an installed run.
func validateStepChangePaths(s session.Step, where string) error {
	for _, list := range [][]string{s.Added, s.Modified, s.Deleted} {
		for _, p := range list {
			if err := snapshot.ValidatePath(p); err != nil {
				return fmt.Errorf("%s: invalid changed path %q: %w", where, p, err)
			}
		}
	}
	return nil
}

