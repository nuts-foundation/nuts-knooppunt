package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const sessionCookie = "gf_sandbox_session"

// secureCookies reports whether the session cookie carries Secure. It reads
// SANDBOX_PUBLIC_URL rather than the scheme of the incoming request, because
// the hosted sandbox sits behind a TLS-terminating proxy: the browser speaks
// https while the request reaching this process is plain http. The public URL
// is the only value here that describes what the browser actually uses.
//
// Setting it unconditionally is not an option: over plain http a Secure cookie
// is dropped by every browser except on localhost, which would silently break
// the local demo.
//
// The scheme is compared case-insensitively because RFC 3986 section 3.1
// makes it so; "HTTPS://host" is a valid https URL and must not quietly
// produce a cookie without Secure.
func secureCookies() bool {
	parsed, err := url.Parse(sandboxPublicURL())
	if err != nil {
		return false
	}
	return strings.EqualFold(parsed.Scheme, "https")
}

// clearSessionCookie writes the deletion cookie. Both /demo/logout and
// /demo/reset end a session and each carried its own copy of these attributes.
// A cookie is only deleted when the Name and Path match the one that was set,
// so two copies were two chances to drift out of that agreement.
func clearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, Secure: secure, MaxAge: -1,
	})
}

// authSession is the internal record of a signed-in practitioner. It is never
// rendered and never logged; templates receive the Session view model instead.
type authSession struct {
	// ID is the session's own store key, set by sessionStore.create. It is the
	// cookie value, so it is a credential: never render it and never log it.
	// lockOwner exists to keep it out of responses.
	ID            string
	DeziNumber    string
	Initials      string
	SurnamePrefix string
	Surname       string
	OrgURA        string
	OrgName       string
	RoleCode      string
	RoleName      string
	RoleRegistry  string
	ExpiresAt     time.Time
}

// firstLetter returns the uppercased first rune of s, or "" if s is blank
// once trimmed. It decodes a full rune rather than slicing the first byte,
// so a surname starting with a multi-byte character (e.g. "Özdemir") yields
// its actual initial instead of an invalid, truncated byte.
func firstLetter(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	r, _ := utf8.DecodeRuneInString(trimmed)
	return strings.ToUpper(string(r))
}

// view derives the small, render-safe projection the top bar consumes.
func (a authSession) view() Session {
	initials := firstLetter(a.Initials)
	if fields := strings.Fields(a.Surname); len(fields) > 0 {
		// The surname's own leading words can be a Dutch tussenvoegsel
		// (e.g. "el" in "el Amrani"); the avatar initial comes from the
		// capitalized core name, i.e. the last word, not the first byte
		// of the whole field.
		initials += firstLetter(fields[len(fields)-1])
	}
	// No title. The v0.7 attestation carries initials, a surname prefix and a
	// surname, and nothing that says "Dr."; inventing one presents a courtesy
	// title as though Dezi had asserted it. A real EHR may well know a title
	// from its own personnel records, but it would not be learning it here.
	// What this view shows is what the attestation carries, and no more.
	name := a.fullName()

	// The role and organization are shown as the attestation spells them,
	// in Dutch. Translating them meant a hardcoded table of role codes and
	// legal names that only ever covered the demo persona and silently fell
	// through to the Dutch value for anyone else.
	return Session{
		Initials:    initials,
		Name:        name,
		Description: fmt.Sprintf("%s · UZI %s · %s", a.RoleName, a.DeziNumber, a.OrgName),
	}
}

// fullName is the practitioner's name as the attestation spells it: initials,
// surname prefix and surname, without a title.
func (a authSession) fullName() string {
	return strings.Join(strings.Fields(strings.Join([]string{a.Initials, a.SurnamePrefix, a.Surname}, " ")), " ")
}

// lockOwner derives the demo-lock owner from a session. It hashes rather than
// using the session ID directly: the ID is the cookie value, and handleLock
// echoes the owner back in its JSON response, where the raw value would reach
// proxy and access logs. A truncated digest is enough to tell a handful of
// concurrent demo runs apart, and it cannot be replayed as a cookie.
func lockOwner(session *authSession) string {
	sum := sha256.Sum256([]byte(session.ID))
	return base64.RawURLEncoding.EncodeToString(sum[:9])
}

type sessionStore struct {
	mu       sync.Mutex
	sessions map[string]authSession
	now      func() time.Time

	// onDrop is called with a session id whenever that session stops existing:
	// logout, expiry on read, the sweep in create, or reset. The lock registry
	// subscribes to it, because lock ownership derives from the session id and a
	// lock outliving its session is one nobody can release. Optional; nil in
	// tests that build a store directly.
	onDrop func(sessionID string)
}

func newSessionStore() *sessionStore {
	return &sessionStore{sessions: map[string]authSession{}, now: time.Now}
}

func newSessionID() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

// create stores a signed-in practitioner and sweeps expired sessions, which is
// what actually bounds this map. Reaping in get only reaches sessions that are
// presented again; one whose cookie is discarded after expiry is never looked
// up and would otherwise stay for the lifetime of the process.
//
// The sweep collects the swept ids and calls onDrop only after the mutex is
// released: onDrop reaches into the lock registry, which has its own mutex, and
// calling it while holding s.mu would invite a lock-order inversion against
// code that takes the two in the other order.
func (s *sessionStore) create(a authSession) string {
	id := newSessionID()
	a.ID = id

	s.mu.Lock()
	now := s.now()
	var swept []string
	for key, session := range s.sessions {
		if now.After(session.ExpiresAt) {
			delete(s.sessions, key)
			swept = append(swept, key)
		}
	}
	s.sessions[id] = a
	onDrop := s.onDrop
	s.mu.Unlock()

	if onDrop != nil {
		for _, key := range swept {
			onDrop(key)
		}
	}
	return id
}

// storeIfLive runs store while holding the session lock, and only if the session
// still exists and has not expired. It reports whether store ran.
//
// This is how anything derived from a session is kept in step with it. A
// retrieval runs for as long as the source takes, and a sign-out in the meantime
// clears what that session held; without this the finishing request would write
// its result back afterwards, under an owner that no longer exists, where no
// later sweep can reach it. Checking liveness separately before storing would
// not close that window, because the session can end between the check and the
// write. Holding s.mu across both is what closes it.
//
// store must not take the session lock again, and must not call into anything
// that does.
func (s *sessionStore) storeIfLive(id string, store func()) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[id]
	if !ok || s.now().After(session.ExpiresAt) {
		return false
	}
	store()
	return true
}

func (s *sessionStore) get(id string) (authSession, bool) {
	s.mu.Lock()
	a, ok := s.sessions[id]
	if !ok {
		s.mu.Unlock()
		return authSession{}, false
	}
	if s.now().After(a.ExpiresAt) {
		// Reap on read, the same way clientStateStore.take drops what it hands
		// back. create sweeps the rest, so this only saves the map from
		// holding an entry until the next sign-in.
		delete(s.sessions, id)
		onDrop := s.onDrop
		s.mu.Unlock()

		if onDrop != nil {
			onDrop(id)
		}
		return authSession{}, false
	}
	s.mu.Unlock()
	return a, true
}

func (s *sessionStore) drop(id string) {
	s.mu.Lock()
	_, existed := s.sessions[id]
	delete(s.sessions, id)
	onDrop := s.onDrop
	s.mu.Unlock()

	if existed && onDrop != nil {
		onDrop(id)
	}
}

func (s *sessionStore) dropAll() {
	s.mu.Lock()
	ids := make([]string, 0, len(s.sessions))
	for id := range s.sessions {
		ids = append(ids, id)
	}
	clear(s.sessions)
	onDrop := s.onDrop
	s.mu.Unlock()

	if onDrop != nil {
		for _, id := range ids {
			onDrop(id)
		}
	}
}
