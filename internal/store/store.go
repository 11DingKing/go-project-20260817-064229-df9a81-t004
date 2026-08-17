package store

import (
	"encoding/json"
	"os"
	"sync"
	"time"

	"euroautofund/internal/domain"
)

// Data holds all persisted application state.
type Data struct {
	Users         map[string]*domain.User           `json:"users"`
	Sessions      map[string]*domain.Session        `json:"sessions"`
	Batches       map[string]*domain.Batch          `json:"batches"`
	Projects      map[string]*domain.Project        `json:"projects"`
	Reviews       map[string]*domain.Review         `json:"reviews"`
	Disbursements map[string]*domain.Disbursement   `json:"disbursements"`
	Milestones    map[string]*domain.Milestone      `json:"milestones"`
	Progress      map[string]*domain.ProgressReport `json:"progress"`
	AuditLogs     []*domain.AuditLog                `json:"audit_logs"`
	Waitlists     map[string][]string               `json:"waitlists"`
}

// Store is a thread-safe in-memory store with JSON file persistence.
type Store struct {
	mu   sync.RWMutex
	data *Data
	path string
}

// New creates a new store. If path is non-empty, data is loaded from and
// persisted to that file.
func New(path string) *Store {
	s := &Store{
		path: path,
		data: newData(),
	}
	if path != "" {
		s.load()
	}
	return s
}

func newData() *Data {
	return &Data{
		Users:         make(map[string]*domain.User),
		Sessions:      make(map[string]*domain.Session),
		Batches:       make(map[string]*domain.Batch),
		Projects:      make(map[string]*domain.Project),
		Reviews:       make(map[string]*domain.Review),
		Disbursements: make(map[string]*domain.Disbursement),
		Milestones:    make(map[string]*domain.Milestone),
		Progress:      make(map[string]*domain.ProgressReport),
		Waitlists:     make(map[string][]string),
	}
}

// View executes fn with a read lock held. The callback may return an error.
func (s *Store) View(fn func(d *Data) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return fn(s.data)
}

// Mutate executes fn with an exclusive write lock. On success the data is
// persisted to disk (if a path is configured). On error the in-memory
// changes are NOT rolled back; callers should ensure fn fails fast before
// mutating to preserve consistency.
func (s *Store) Mutate(fn func(d *Data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(s.data); err != nil {
		return err
	}
	return s.persistLocked()
}

func (s *Store) persistLocked() error {
	if s.path == "" {
		return nil
	}
	tmp := s.path + ".tmp"
	data, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *Store) load() {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var d Data
	if err := json.Unmarshal(data, &d); err != nil {
		return
	}
	if d.Users == nil {
		d.Users = make(map[string]*domain.User)
	}
	if d.Sessions == nil {
		d.Sessions = make(map[string]*domain.Session)
	}
	if d.Batches == nil {
		d.Batches = make(map[string]*domain.Batch)
	}
	if d.Projects == nil {
		d.Projects = make(map[string]*domain.Project)
	}
	if d.Reviews == nil {
		d.Reviews = make(map[string]*domain.Review)
	}
	if d.Disbursements == nil {
		d.Disbursements = make(map[string]*domain.Disbursement)
	}
	if d.Milestones == nil {
		d.Milestones = make(map[string]*domain.Milestone)
	}
	if d.Progress == nil {
		d.Progress = make(map[string]*domain.ProgressReport)
	}
	if d.Waitlists == nil {
		d.Waitlists = make(map[string][]string)
	}
	if d.AuditLogs == nil {
		d.AuditLogs = []*domain.AuditLog{}
	}
	s.data = &d
}

// Clone deep-copies a value via JSON round-trip. Used to return safe copies
// from the store without leaking internal pointers.
func Clone[T any](v T) T {
	b, _ := json.Marshal(v)
	var result T
	json.Unmarshal(b, &result)
	return result
}

// Now returns the current time, useful for testing overrides.
func Now() time.Time {
	return time.Now()
}
