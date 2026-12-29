// Package badger provides persistent store implementations backed by BadgerDB.
// All four store interfaces (GraphStore, VectorIndex, KVStore, EventLog) share
// a single BadgerDB instance, using key prefixes for isolation.
package badger

import (
	"fmt"
	"sync"
	"time"

	badgerdb "github.com/dgraph-io/badger/v4"
)

const defaultGCInterval = 5 * time.Minute

// DB wraps a shared BadgerDB instance and runs periodic value-log GC.
type DB struct {
	inner     *badgerdb.DB
	path      string
	stopGC    chan struct{}
	gcWG      sync.WaitGroup
	closeOnce sync.Once
	closeErr  error
}

// Open opens or creates a BadgerDB at the given directory path.
func Open(path string) (*DB, error) {
	opts := badgerdb.DefaultOptions(path).
		WithLogger(nil) // silence BadgerDB's default logger
	db, err := badgerdb.Open(opts)
	if err != nil {
		return nil, fmt.Errorf("badger open %q: %w", path, err)
	}
	wrapped := &DB{
		inner:  db,
		path:   path,
		stopGC: make(chan struct{}),
	}
	wrapped.gcWG.Add(1)
	go wrapped.gcLoop()
	return wrapped, nil
}

func (d *DB) gcLoop() {
	defer d.gcWG.Done()
	ticker := time.NewTicker(defaultGCInterval)
	defer ticker.Stop()
	for {
		select {
		case <-d.stopGC:
			return
		case <-ticker.C:
			for i := 0; i < 4; i++ {
				if err := d.inner.RunValueLogGC(0.5); err != nil {
					break
				}
			}
		}
	}
}

// RunGC triggers one value-log garbage collection pass immediately.
func (d *DB) RunGC() error {
	return d.inner.RunValueLogGC(0.5)
}

// Inner returns the underlying BadgerDB instance.
func (d *DB) Inner() *badgerdb.DB { return d.inner }

// Close stops background maintenance and closes the BadgerDB instance.
func (d *DB) Close() error {
	d.closeOnce.Do(func() {
		close(d.stopGC)
		d.gcWG.Wait()
		d.closeErr = d.inner.Close()
	})
	return d.closeErr
}
