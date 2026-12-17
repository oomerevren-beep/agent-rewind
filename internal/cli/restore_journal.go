package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/snapshot"
)

const restoreJournalName = "restore-pending.json"

type restoreJournal struct {
	Version   int               `json:"version"`
	State     string            `json:"state"`
	StartedAt time.Time         `json:"started_at"`
	Before    snapshot.Manifest `json:"before"`
	Target    snapshot.Manifest `json:"target"`
}

func (e env) restoreJournalPath() string {
	return filepath.Join(e.rwDir, restoreJournalName)
}

func writeRestoreJournal(path string, j restoreJournal) error {
	b, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".restore-journal-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// recoverInterruptedRestore is called during CLI startup. The restore lock
// makes recovery mutually exclusive with every other rewind operation. An
// applying journal means the previous process did not commit; restore its
// pre-operation snapshot before allowing the requested command to continue.
func (e env) recoverInterruptedRestore() (bool, error) {
	return e.recoverInterruptedRestoreCheckpoint(nil)
}

// recoverInterruptedRestoreCheckpoint accepts an optional callback for child-
// process interruption tests. Normal command startup calls the nil-hook path.
func (e env) recoverInterruptedRestoreCheckpoint(checkpoint func(string)) (bool, error) {
	path := e.restoreJournalPath()
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("restore journal %s is not a regular file; inspect it before continuing", path)
	}
	lk, err := acquireLock(e.rwDir)
	if err != nil {
		return false, err
	}
	defer lk.Release()
	b, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	var j restoreJournal
	if err := json.Unmarshal(b, &j); err != nil {
		return false, fmt.Errorf("reading interrupted restore journal: %w", err)
	}
	if j.Version != 1 || (j.State != "applying" && j.State != "committed") {
		return false, fmt.Errorf("restore journal has unsupported version/state (%d/%q); inspect %s", j.Version, j.State, path)
	}
	if j.State == "applying" {
		if checkpoint != nil {
			checkpoint("before-restore-recovery")
		}
		var recoveryErr error
		if checkpoint == nil {
			recoveryErr = snapshot.RestoreRecovery(e.root, e.st, j.Before)
		} else {
			recoveryErr = snapshot.RestoreRecoveryWithCheckpoint(e.root, e.st, j.Before, func(stage string) {
				checkpoint("recovery-" + stage)
			})
		}
		if recoveryErr != nil {
			return false, fmt.Errorf("interrupted restore recovery failed; journal remains at %s: %w", path, recoveryErr)
		}
		if checkpoint != nil {
			checkpoint("after-restore-recovery-before-journal-removal")
		}
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return false, fmt.Errorf("workspace recovery completed, but could not remove journal %s: %w", path, err)
	}
	return j.State == "applying", nil
}
