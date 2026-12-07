// Package exportstore keeps finished export files in memory for a short time
// and serves them over HTTP.
//
// The download route is deliberately outside the server's inbound
// authentication: the unguessable entry id is the authorisation. Ids are
// therefore never logged or echoed, and unknown, expired and wrong-filename
// requests all get the same 404. Entries are lost on restart by design.
package exportstore

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// MaxEntries caps how many files the store holds; the oldest is evicted.
	MaxEntries = 20
	// MaxBytes caps the total size of the stored files; the oldest are
	// evicted, and a single file larger than this is refused.
	MaxBytes = 32 << 20
)

// idBytes is the amount of crypto/rand entropy in an entry id.
const idBytes = 32

// Entry is one stored file. Data is shared with the store and must be
// treated as read-only.
type Entry struct {
	ID      string // 32 random bytes, base64.RawURLEncoding (43 chars)
	Name    string
	MIME    string
	SHA256  string // lowercase hex
	Data    []byte
	Created time.Time
	Expires time.Time
}

// Store is an in-memory, TTL-bounded set of export files. It is safe for
// concurrent use.
type Store struct {
	ttl time.Duration
	now func() time.Time

	mu      sync.Mutex
	entries []Entry // insertion order, oldest first
	size    int     // total len(Data) over entries
}

// New returns an empty store whose entries live for ttl, measured with now.
func New(ttl time.Duration, now func() time.Time) *Store {
	return &Store{ttl: ttl, now: now}
}

// Put stores a copy of data under a fresh random id, evicting the oldest
// entries as needed to stay within MaxEntries and MaxBytes.
func (s *Store) Put(name, mime string, data []byte) (Entry, error) {
	if err := validName(name); err != nil {
		return Entry{}, err
	}
	if len(data) > MaxBytes {
		return Entry{}, fmt.Errorf("export is %d bytes, over the %d-byte limit", len(data), MaxBytes)
	}
	id, err := newID()
	if err != nil {
		return Entry{}, err
	}
	sum := sha256.Sum256(data)

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.sweepLocked(now)
	for len(s.entries) > 0 && (len(s.entries)+1 > MaxEntries || s.size+len(data) > MaxBytes) {
		s.size -= len(s.entries[0].Data)
		s.entries[0] = Entry{}
		s.entries = s.entries[1:]
	}
	e := Entry{
		ID:      id,
		Name:    name,
		MIME:    mime,
		SHA256:  hex.EncodeToString(sum[:]),
		Data:    bytes.Clone(data),
		Created: now,
		Expires: now.Add(s.ttl),
	}
	s.entries = append(s.entries, e)
	s.size += len(e.Data)
	return e, nil
}

// Get returns the live entry with the given id. Entries can be read any
// number of times until they expire.
func (s *Store) Get(id string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked(s.now())
	var found Entry
	ok := false
	// Compare against every entry in constant time so lookup timing does not
	// depend on how much of an id matches.
	for _, e := range s.entries {
		if subtle.ConstantTimeCompare([]byte(e.ID), []byte(id)) == 1 {
			found, ok = e, true
		}
	}
	return found, ok
}

// Sweep drops expired entries.
func (s *Store) Sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked(s.now())
}

// Len returns the number of live entries, after sweeping expired ones.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked(s.now())
	return len(s.entries)
}

// sweepLocked drops entries that have expired at now. s.mu must be held.
func (s *Store) sweepLocked(now time.Time) {
	kept := s.entries[:0]
	for _, e := range s.entries {
		if now.Before(e.Expires) {
			kept = append(kept, e)
		} else {
			s.size -= len(e.Data)
		}
	}
	clear(s.entries[len(kept):]) // release dropped data
	s.entries = kept
}

// Handler serves stored files. It expects to be mounted on a pattern with
// {id} and {filename} wildcards, e.g. "GET /exports/{id}/{filename}", and
// answers unknown ids, expired ids and filename mismatches with the same 404.
func (s *Store) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e, ok := s.Get(r.PathValue("id"))
		if !ok || subtle.ConstantTimeCompare([]byte(e.Name), []byte(r.PathValue("filename"))) != 1 {
			notFound(w)
			return
		}
		h := w.Header()
		h.Set("Content-Type", e.MIME)
		h.Set("Content-Disposition", `attachment; filename="`+e.Name+`"`)
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, e.Name, e.Created, bytes.NewReader(e.Data))
	})
}

// notFoundBody is the fixed 404 body; it never mentions the requested id.
const notFoundBody = "404 page not found\n"

// notFound writes the one 404 response every failed lookup shares.
func notFound(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(notFoundBody))
}

// newID returns idBytes of crypto/rand entropy, base64url-encoded.
func newID() (string, error) {
	b := make([]byte, idBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate export id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// validName rejects filenames that cannot be a single URL path segment or
// placed verbatim inside a quoted Content-Disposition filename.
func validName(name string) error {
	if name == "" {
		return errors.New("export filename is empty")
	}
	if strings.ContainsAny(name, `/"\`) || strings.ContainsFunc(name, func(r rune) bool {
		return r < 0x20 || r == 0x7f
	}) {
		return fmt.Errorf("export filename %q contains a forbidden character", name)
	}
	return nil
}
