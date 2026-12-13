package main

import (
	"cmp"
	"slices"
	"sync"
)

// syncPolicyTargetLocks serializes writes to the same app while leaving
// disjoint apps free to patch in parallel
type syncPolicyTargetLocks struct {
	mu    sync.Mutex
	byKey map[syncPolicyAppKey]*sync.Mutex
}

// newSyncPolicyTargetLocks builds an empty lock table
func newSyncPolicyTargetLocks() *syncPolicyTargetLocks {
	return &syncPolicyTargetLocks{byKey: make(map[syncPolicyAppKey]*sync.Mutex)}
}

// mutex is the lock for one app and namespace
func (s *syncPolicyTargetLocks) mutex(key syncPolicyAppKey) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byKey == nil {
		s.byKey = make(map[syncPolicyAppKey]*sync.Mutex)
	}
	m, ok := s.byKey[key]
	if !ok {
		m = &sync.Mutex{}
		s.byKey[key] = m
	}
	return m
}

// uniqueSortedSyncPolicyKeys is a stable lock order for one save
func uniqueSortedSyncPolicyKeys(keys []syncPolicyAppKey) []syncPolicyAppKey {
	if len(keys) == 0 {
		return nil
	}
	out := slices.Clone(keys)
	slices.SortFunc(out, func(a, b syncPolicyAppKey) int {
		if n := cmp.Compare(a.name, b.name); n != 0 {
			return n
		}
		return cmp.Compare(a.namespace, b.namespace)
	})
	uniq := out[:0]
	var prev syncPolicyAppKey
	seen := false
	for _, k := range out {
		if seen && k == prev {
			continue
		}
		uniq = append(uniq, k)
		prev = k
		seen = true
	}
	return uniq
}

// lockAll holds every target this save will write, so a later save cannot
// patch one of them until this save has finished all of its writes
func (s *syncPolicyTargetLocks) lockAll(keys []syncPolicyAppKey) {
	for _, key := range uniqueSortedSyncPolicyKeys(keys) {
		s.mutex(key).Lock()
	}
}

// unlockAll releases the locks taken by lockAll
func (s *syncPolicyTargetLocks) unlockAll(keys []syncPolicyAppKey) {
	sorted := uniqueSortedSyncPolicyKeys(keys)
	for i := len(sorted) - 1; i >= 0; i-- {
		s.mutex(sorted[i]).Unlock()
	}
}
