package main

import (
	"slices"
	"sync"
)

// maxItems caps the memory that anonymous callers can fill. In JSON a character takes
// up to 6 bytes, so a full list is about 660 KB.
const maxItems = 100

type item struct {
	Name string `json:"name"`
	Note string `json:"note"`
	ID   int    `json:"id"`
}

// store keeps the items in memory, in creation order. It is safe for concurrent use.
type store struct {
	mu     sync.RWMutex
	items  []item
	lastID int
	limit  int
}

func newStore(limit int) *store { return &store{limit: limit} }

// add gives the item the next id. It returns false when the store is full.
func (s *store) add(it item) (item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items) >= s.limit {
		return item{}, false
	}
	s.lastID++
	it.ID = s.lastID
	s.items = append(s.items, it)
	return it, true
}

func (s *store) list() []item {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]item{}, s.items...) // never nil: an empty list is [] in JSON
}

func (s *store) get(id int) (item, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if i := s.index(id); i >= 0 {
		return s.items[i], true
	}
	return item{}, false
}

func (s *store) delete(id int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return false
	}
	s.items = slices.Delete(s.items, i, i+1)
	return true
}

// index returns the position of the item, or -1. The caller holds the lock.
func (s *store) index(id int) int {
	return slices.IndexFunc(s.items, func(it item) bool { return it.ID == id })
}
