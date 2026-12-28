package store

import (
	"errors"
	"slices"
	"strings"
)

// Snippets are explicit saves, independent of the rolling execution history.
type Snippet struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	SQL          string `json:"sql"`
	ConnectionID string `json:"connectionId,omitempty"`
}

func (s *Store) Snippets() []Snippet {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.snippets)
}

func (s *Store) SaveSnippet(v Snippet) error {
	v.Name = strings.TrimSpace(v.Name)
	if v.Name == "" || strings.TrimSpace(v.SQL) == "" {
		return errors.New("a name and SQL are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if v.ID == "" {
		v.ID = newID()
	}
	next := []Snippet{v}
	for _, old := range s.snippets {
		if old.ID != v.ID {
			next = append(next, old)
		}
	}
	return s.replaceSnippetsLocked(next)
}

func (s *Store) DeleteSnippet(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(s.snippets), func(v Snippet) bool { return v.ID == id })
	return s.replaceSnippetsLocked(next)
}

func (s *Store) replaceSnippetsLocked(next []Snippet) error {
	previous := s.snippets
	s.snippets = next
	if err := s.saveLocked(); err != nil {
		s.snippets = previous
		return err
	}
	return nil
}
