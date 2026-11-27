// Package testutil supplies isolated databases and an immutable external-store test double.
package testutil

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/database"
)

func DB(t *testing.T) *database.DB {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "app.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err = db.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return db
}

type Store struct {
	mu                      sync.Mutex
	Objects                 map[string][]byte
	PutErr, GetErr, ListErr error
}

func (s *Store) Put(_ context.Context, key string, b io.ReadSeeker, _, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.PutErr != nil {
		return s.PutErr
	}
	data, err := io.ReadAll(b)
	if err != nil {
		return err
	}
	if s.Objects == nil {
		s.Objects = map[string][]byte{}
	}
	if existing, ok := s.Objects[key]; ok && !bytes.Equal(existing, data) {
		return errors.New("immutable content mismatch")
	}
	s.Objects[key] = data
	return nil
}
func (s *Store) Get(_ context.Context, key string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.GetErr != nil {
		return nil, s.GetErr
	}
	b, ok := s.Objects[key]
	if !ok {
		return nil, errors.New("not found")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}
func (s *Store) List(_ context.Context, prefix string, visit func(string) error) error {
	s.mu.Lock()
	if s.ListErr != nil {
		s.mu.Unlock()
		return s.ListErr
	}
	var keys []string
	for k := range s.Objects {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	s.mu.Unlock()
	sort.Strings(keys)
	for _, k := range keys {
		if err := visit(k); err != nil {
			return err
		}
	}
	return nil
}
