// Package session keeps anonymous quiz sessions: one stored record per user,
// holding the answers given so far (US-04).
//
// A session stores answers only. The current question, the progress and
// whether the quiz is finished are never stored: they are recomputed by
// replaying the answers through quiz.ResumeRun on every request, so they
// cannot disagree with the answers and the server stays the only one that
// decides them (US-10, US-13).
//
// The package depends only on the standard library and internal/quiz. Storage
// sits behind Store: MemoryStore for tests, package dynamo for AWS.
package session

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"recoveryquiz/internal/quiz"
)

// TTL is how long a session lives after it is created. It is long enough to
// come back after a refresh or briefly closing the page, and short enough
// that anonymous data does not pile up. DynamoDB deletes expired items with
// its TTL feature, but that can lag by hours, so every read checks the expiry
// itself.
const TTL = 24 * time.Hour

var (
	// ErrNotFound means there is no live session with that ID: it never
	// existed, its ID is malformed, or it has expired. The client cannot tell
	// these apart, and does not need to: it starts a new quiz.
	ErrNotFound = errors.New("session not found")
	// ErrExists is returned by Store.Create when the ID is already taken. With
	// random 122-bit IDs it does not happen in practice; it is an internal
	// error, never the client's fault.
	ErrExists = errors.New("session already exists")
	// ErrConflict is returned by Store.Update when the stored session is not
	// at the version the caller read: another request wrote it in between,
	// or it is gone. Service retries from a fresh read, so it never reaches
	// a client as such.
	ErrConflict = errors.New("session changed since it was read")
)

// Session is one stored quiz session.
type Session struct {
	// ID is a random UUID (version 4, lowercase), see NewID.
	ID string
	// Answers are the answers given so far, in the order given.
	Answers []quiz.Answer
	// ScoringVersion is quiz.ScoringVersion when the session was created; its
	// result is always computed with it (US-13).
	ScoringVersion string
	// Language is the language chosen at the start (US-20), kept for the
	// whole session: every question and result is shown in it. Empty in
	// sessions stored before US-20, which are quiz.DefaultLanguage.
	Language quiz.Language
	// Version counts writes, for optimistic locking (US-12). It is 1 when the
	// session is created.
	Version int64
	// ExpiresAt is when the session stops existing, to the second.
	ExpiresAt time.Time
}

// Expired reports whether s no longer exists at now. A session is gone from
// its ExpiresAt second on.
func (s Session) Expired(now time.Time) bool {
	return !now.Before(s.ExpiresAt)
}

// Store keeps sessions. Implementations must be safe for concurrent use and
// must not share memory with their callers: a Session passed in or returned
// can be changed without affecting what is stored.
type Store interface {
	// Create stores s. It returns ErrExists, and changes nothing, if a
	// session with s.ID is already stored.
	Create(ctx context.Context, s Session) error
	// Get returns the session with id, or ErrNotFound. It does not check
	// expiry (Service does), so it may return an expired session that has
	// not been deleted yet.
	Get(ctx context.Context, id string) (Session, error)
	// Update replaces the answers of session id and sets its Version to
	// version+1, only if the stored Version is version. Otherwise, also when
	// there is no session id, it returns ErrConflict and changes nothing (in
	// particular, it never creates a session). Nothing else is changed:
	// ScoringVersion, Language and ExpiresAt stay as created.
	//
	// It is a compare-and-set, atomic in storage (a DynamoDB conditional
	// write), so of concurrent updates from the same version exactly one
	// wins (US-12).
	Update(ctx context.Context, id string, version int64, answers []quiz.Answer) error
}

// NewID returns a random version 4 UUID in its canonical lowercase form. It
// is the only secret a session has, so it comes from crypto/rand.
func NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generating session ID: %w", err)
	}
	b[6] = b[6]&0x0f | 0x40 // version 4
	b[8] = b[8]&0x3f | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// ValidID reports whether id has the form NewID produces. Anything else is
// refused before it reaches storage.
func ValidID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		case 14:
			if c != '4' {
				return false
			}
		case 19:
			if c != '8' && c != '9' && c != 'a' && c != 'b' {
				return false
			}
		default:
			if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
				return false
			}
		}
	}
	return true
}
