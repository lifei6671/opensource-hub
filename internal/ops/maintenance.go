package ops

import "errors"

// Maintenance excludes both the app writer and Litestream for migration/recovery.
func Maintenance(path string) (func() error, error) {
	w, err := Lock(path + ".writer.lock")
	if err != nil {
		return nil, err
	}
	r, err := Lock(path + ".replicator.lock")
	if err != nil {
		w.Close()
		return nil, err
	}
	return func() error { return errors.Join(r.Close(), w.Close()) }, nil
}
