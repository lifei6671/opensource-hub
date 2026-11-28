package ops

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Receipts describe operator commands, not a promise of recoverability.
// Bind them to the installed replica generation so a restored database cannot
// inherit an unrelated success signal. They contain no paths, URLs or secrets.
type Receipt struct {
	InstanceUID   string             `json:"instance_uid"`
	ReplicaPrefix string             `json:"replica_prefix"`
	LastAttempt   time.Time          `json:"last_attempt_at"`
	LastSuccess   *time.Time         `json:"last_success_at"`
	Succeeded     bool               `json:"succeeded"`
	ErrorCode     string             `json:"error_code,omitempty"`
	InProgress    bool               `json:"in_progress,omitempty"`
	Snapshot      *SnapshotReference `json:"snapshot,omitempty"`
}

// A relative object filename and its trusted compressed hash, never a URL/path.
type SnapshotReference struct {
	Manifest string `json:"manifest"`
	SHA256   string `json:"sha256"`
}

func receiptPath(statePath, kind string) (string, error) {
	if kind != "snapshot" && kind != "restore-check" {
		return "", errors.New("unknown operation receipt")
	}
	return statePath + "." + kind + ".json", nil
}
func LoadReceipt(statePath, kind string, s State) (*Receipt, error) {
	path, e := receiptPath(statePath, kind)
	if e != nil {
		return nil, e
	}
	b, e := os.ReadFile(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var r Receipt
	if e = json.Unmarshal(b, &r); e != nil {
		return nil, e
	}
	if r.InstanceUID != s.InstanceUID || r.ReplicaPrefix != s.ReplicaPrefix {
		return nil, nil
	}
	return &r, nil
}
func RecordOperation(statePath, kind string, expected State, operationError error) error {
	return recordOperation(statePath, kind, expected, operationError, false, nil)
}
func BeginOperation(statePath, kind string, expected State) error {
	return recordOperation(statePath, kind, expected, nil, true, nil)
}
func recordOperation(statePath, kind string, expected State, operationError error, running bool, target *SnapshotReference) error {
	path, e := receiptPath(statePath, kind)
	if e != nil {
		return e
	}
	lock, e := Lock(statePath + ".receipts.lock")
	if e != nil {
		return e
	}
	defer lock.Close()
	s, e := LoadState(statePath)
	if e != nil {
		return e
	}
	if s.InstanceUID != expected.InstanceUID || s.ReplicaPrefix != expected.ReplicaPrefix {
		return errors.New("instance generation changed during operation; receipt not recorded")
	}
	old, e := LoadReceipt(statePath, kind, s)
	if e != nil {
		return e
	}
	now := time.Now().UTC()
	r := Receipt{InstanceUID: s.InstanceUID, ReplicaPrefix: s.ReplicaPrefix, LastAttempt: now, Succeeded: operationError == nil && !running, InProgress: running}
	if old != nil {
		r.LastSuccess = old.LastSuccess
		r.Snapshot = old.Snapshot
	}
	if operationError == nil && !running {
		r.LastSuccess = &now
		r.Snapshot = target
	} else if operationError != nil {
		r.ErrorCode = "operation_failed"
	}
	b, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".operation-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = f.Chmod(0600); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), path)
}
