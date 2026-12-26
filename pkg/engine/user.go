package engine

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var usernameRegex = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

const (
	userSaltBytes          = 16
	userDerivedKeyBytes    = 32
	userPasswordIterations = 120000

	maxFailedLoginAttempts = 3
	loginLockoutDuration   = 5 * time.Minute
)

// userNow is replaceable in tests to exercise lockout expiry without waiting.
var userNow = time.Now

// userRecord is the storage format for users/<game>/<username>.
// Timestamps are Unix epoch seconds (UTC); the language has no date/time format yet.
type userRecord struct {
	name string
	salt []byte
	hash []byte

	created   int64
	lastLogin int64
}

// loginAttempt tracks failed logins in memory only. Restarting the process
// resets all counters; the account file records only the last successful login.
type loginAttempt struct {
	failures    int
	lockedUntil time.Time
}

// LoginThrottle is an in-memory failed-login lockout table shared by sessions.
type LoginThrottle struct {
	mu          sync.Mutex
	maxFailures int
	lockout     time.Duration
	attempts    map[string]loginAttempt
}

func NewLoginThrottle() *LoginThrottle {
	return &LoginThrottle{
		maxFailures: maxFailedLoginAttempts,
		lockout:     loginLockoutDuration,
		attempts:    make(map[string]loginAttempt),
	}
}

func (t *LoginThrottle) Check(key string) (bool, time.Duration) {
	if t == nil {
		return true, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	st, ok := t.attempts[key]
	if !ok {
		return true, 0
	}
	now := userNow()
	if st.failures >= t.maxFailures && now.Before(st.lockedUntil) {
		return false, st.lockedUntil.Sub(now)
	}
	if st.failures >= t.maxFailures {
		// Lockout window elapsed: clear and allow a fresh sequence.
		delete(t.attempts, key)
	}
	return true, 0
}

func (t *LoginThrottle) RecordFailure(key string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.attempts[key]
	st.failures++
	if st.failures >= t.maxFailures {
		st.lockedUntil = userNow().Add(t.lockout)
	}
	t.attempts[key] = st
}

func (t *LoginThrottle) Reset(key string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.attempts, key)
}

func loginThrottleKey(username string, salt []byte) string {
	return username + "\x00" + hex.EncodeToString(salt)
}

func (e *Engine) loginThrottleTable() *LoginThrottle {
	e.mu.RLock()
	t := e.loginThrottle
	e.mu.RUnlock()
	if t == nil {
		return NewLoginThrottle()
	}
	return t
}

func (e *Engine) SetLoginThrottle(t *LoginThrottle) {
	if t == nil {
		return
	}
	e.mu.Lock()
	e.loginThrottle = t
	e.mu.Unlock()
}

// getUsersPath returns the path to the users directory for the current game
func (e *Engine) getUsersPath() string {
	base, name := e.storageLayoutSnapshot()
	return filepath.Join(base, "users", name)
}

func (e *Engine) getUserFilePath(username string) string {
	// Account files are always stored under the lowercase canonical username.
	return filepath.Join(e.getUsersPath(), strings.ToLower(username))
}

func validateUsername(username string) bool {
	if len(username) < 3 || len(username) > 20 {
		return false
	}
	return usernameRegex.MatchString(username)
}

// normalizeUsername returns the lowercase storage key and the original-cased
// display name. Both use the same ^[a-zA-Z0-9._-]{3,20}$ rule.
func normalizeUsername(username string) (canonical, display string, ok bool) {
	if !validateUsername(username) {
		return "", "", false
	}
	return strings.ToLower(username), username, true
}

// HashPassword combines the password with the global salt and returns the hash.
// This is exposed so it can be used by input_password command.
// Account storage applies a per-user salt and PBKDF2 on top of this value.
func HashPassword(password string) string {
	hash := sha512.New()
	hash.Write([]byte(password + GlobalSalt))
	return hex.EncodeToString(hash.Sum(nil))
}

// pbkdf2SHA256 implements PBKDF2 (RFC 2898/8018) with HMAC-SHA-256 using only
// the Go standard library so MUD builds stay dependency-free.
func pbkdf2SHA256(password, salt []byte, iterations, keyLen int) []byte {
	prf := hmac.New(sha256.New, password)
	hashLen := prf.Size()
	numBlocks := (keyLen + hashLen - 1) / hashLen

	var buf [4]byte
	dk := make([]byte, 0, numBlocks*hashLen)
	u := make([]byte, hashLen)
	for block := 1; block <= numBlocks; block++ {
		prf.Reset()
		prf.Write(salt)
		binary.BigEndian.PutUint32(buf[:], uint32(block))
		prf.Write(buf[:])
		u = prf.Sum(u[:0])
		t := make([]byte, hashLen)
		copy(t, u)
		for n := 2; n <= iterations; n++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(u[:0])
			for i := range t {
				t[i] ^= u[i]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

func deriveUserPasswordHash(credential string, salt []byte) []byte {
	return pbkdf2SHA256([]byte(credential), salt, userPasswordIterations, userDerivedKeyBytes)
}

func newUserRecord(displayName, credential string, created int64) (userRecord, error) {
	salt := make([]byte, userSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return userRecord{}, fmt.Errorf("failed to generate password salt: %w", err)
	}
	return userRecord{
		name:    displayName,
		salt:    salt,
		hash:    deriveUserPasswordHash(credential, salt),
		created: created,
	}, nil
}

func formatUserRecord(rec userRecord) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "_name %s\n", rec.name)
	fmt.Fprintf(&b, "_salt %s\n", hex.EncodeToString(rec.salt))
	fmt.Fprintf(&b, "_hash %s\n", hex.EncodeToString(rec.hash))
	if rec.created > 0 {
		fmt.Fprintf(&b, "_created %d\n", rec.created)
	}
	if rec.lastLogin > 0 {
		fmt.Fprintf(&b, "_last_login %d\n", rec.lastLogin)
	}
	return []byte(b.String())
}

func parseUserRecord(data []byte) (userRecord, error) {
	fields := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) < 2 || !strings.HasPrefix(parts[0], "_") {
			return userRecord{}, fmt.Errorf("malformed user record")
		}
		fields[strings.ToLower(parts[0])] = parts[1]
	}

	name := fields["_name"]
	if !validateUsername(name) {
		return userRecord{}, fmt.Errorf("user record missing or invalid _name")
	}
	saltHex := fields["_salt"]
	hashHex := fields["_hash"]
	if saltHex == "" || hashHex == "" {
		return userRecord{}, fmt.Errorf("user record missing _salt or _hash")
	}
	salt, err := hex.DecodeString(saltHex)
	if err != nil || len(salt) == 0 {
		return userRecord{}, fmt.Errorf("malformed password salt")
	}
	hash, err := hex.DecodeString(hashHex)
	if err != nil || len(hash) == 0 {
		return userRecord{}, fmt.Errorf("malformed password hash")
	}
	rec := userRecord{name: name, salt: salt, hash: hash}
	if rec.created, err = parseUserTimestamp(fields, "_created"); err != nil {
		return userRecord{}, err
	}
	if rec.lastLogin, err = parseUserTimestamp(fields, "_last_login"); err != nil {
		return userRecord{}, err
	}
	return rec, nil
}

func parseUserTimestamp(fields map[string]string, key string) (int64, error) {
	raw, ok := fields[key]
	if !ok {
		return 0, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid %s timestamp", key)
	}
	return n, nil
}

func userRecordFingerprint(rec userRecord) string {
	return rec.name + "\x00" + hex.EncodeToString(rec.salt) + "\x00" +
		hex.EncodeToString(rec.hash) + "\x00" + strconv.FormatInt(rec.created, 10) +
		"\x00" + strconv.FormatInt(rec.lastLogin, 10)
}

// AccountChanged reports whether the logged-in account record was modified
// externally (admin password reset/rename, or another login updating _last_login).
func (e *Engine) AccountChanged() bool {
	user := e.CurrentUser()
	if user == "" {
		return false
	}
	e.mu.RLock()
	fp := e.accountFingerprint
	e.mu.RUnlock()
	if fp == "" {
		return false
	}
	rec, err := e.readUserRecordFile(e.getUserFilePath(user))
	if err != nil {
		return true
	}
	return userRecordFingerprint(rec) != fp
}

func verifyUserRecord(rec userRecord, credential string) bool {
	derived := deriveUserPasswordHash(credential, rec.salt)
	return subtle.ConstantTimeCompare(derived, rec.hash) == 1
}

func (e *Engine) lockUserFile(filePath string) func() {
	if e.Mud != nil {
		return e.Mud.LockFile(filePath)
	}
	return func() {}
}

func (e *Engine) readUserRecordFile(filePath string) (userRecord, error) {
	raw, err := e.Storage.Read(filePath)
	if err != nil {
		return userRecord{}, err
	}
	return parseUserRecord(raw)
}

// CreateUser creates a new user account from the supplied credential.
// The credential may be a pre-hashed input_password value or raw password text;
// it is never stored directly. A fresh per-user random salt is generated.
func (e *Engine) CreateUser(username, credential string) error {
	canonical, display, ok := normalizeUsername(username)
	if !ok {
		return fmt.Errorf("invalid username")
	}

	filePath := e.getUserFilePath(canonical)
	unlock := e.lockUserFile(filePath)
	defer unlock()

	if _, err := e.Storage.Read(filePath); err == nil {
		return fmt.Errorf("user already exists")
	}

	rec, err := newUserRecord(display, credential, userNow().Unix())
	if err != nil {
		return err
	}
	return e.Storage.Write(filePath, formatUserRecord(rec))
}

// RenameUser changes an existing account's canonical username and display name.
// Files are stored under the lowercase canonical username; _name keeps the
// original-cased spelling. A case-only change updates _name without moving files.
func (e *Engine) RenameUser(oldUsername, newUsername string) error {
	oldCanonical, _, ok := normalizeUsername(oldUsername)
	if !ok {
		return fmt.Errorf("invalid username")
	}
	newCanonical, newDisplay, ok := normalizeUsername(newUsername)
	if !ok {
		return fmt.Errorf("invalid username")
	}
	oldPath := e.getUserFilePath(oldCanonical)
	newPath := e.getUserFilePath(newCanonical)

	lockPaths := []string{oldPath, newPath}
	sort.Strings(lockPaths)
	var unlocks []func()
	var lastPath string
	for _, p := range lockPaths {
		if p == lastPath {
			continue
		}
		unlocks = append(unlocks, e.lockUserFile(p))
		lastPath = p
	}
	defer func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}()

	rec, err := e.readUserRecordFile(oldPath)
	if err != nil {
		return fmt.Errorf("user %s not found: %w", oldUsername, err)
	}
	if newCanonical != oldCanonical {
		if _, err := e.Storage.Read(newPath); err == nil {
			return fmt.Errorf("user already exists")
		}
	}

	rec.name = newDisplay
	if err := e.Storage.Write(newPath, formatUserRecord(rec)); err != nil {
		return err
	}
	if newCanonical != oldCanonical {
		if err := e.Storage.Delete(oldPath); err != nil {
			return err
		}
		oldSave := filepath.Join(e.getGameSaveFolderPath(), oldCanonical+".if")
		newSave := filepath.Join(e.getGameSaveFolderPath(), newCanonical+".if")
		if e.Storage.Exists(oldSave) {
			if err := e.Storage.Rename(oldSave, newSave); err != nil {
				return fmt.Errorf("failed to rename save file: %w", err)
			}
		}
		if store := e.sharedStore(); store != nil {
			store.RewriteSharedValue(playerHolderPrefix+oldCanonical, playerHolderPrefix+newCanonical)
			store.RewriteSharedValue(oldCanonical, newCanonical)
			_ = store.FlushSharedState()
		}
	}
	return nil
}

// AuthenticateUser verifies the supplied credential against the stored record.
// Three consecutive failures lock the account for loginLockoutDuration; the
// lockout state is stored in the account file so it survives server restarts.
func (e *Engine) AuthenticateUser(username, credential string) bool {
	canonical, _, ok := normalizeUsername(username)
	if !ok {
		return false
	}

	filePath := e.getUserFilePath(canonical)
	unlock := e.lockUserFile(filePath)
	defer unlock()

	rec, err := e.readUserRecordFile(filePath)
	if err != nil {
		return false
	}

	throttle := e.loginThrottleTable()
	throttleKey := loginThrottleKey(canonical, rec.salt)
	if allowed, _ := throttle.Check(throttleKey); !allowed {
		return false
	}

	if !verifyUserRecord(rec, credential) {
		throttle.RecordFailure(throttleKey)
		return false
	}

	throttle.Reset(throttleKey)
	rec.lastLogin = userNow().Unix()
	_ = e.Storage.Write(filePath, formatUserRecord(rec))
	return true
}

// ResetUserPassword overwrites a user's password with a raw password supplied
// by an administrator. The raw password is passed through HashPassword so it
// matches the credential produced by the standard <password> input prompt.
// It rotates the salt and clears any failed-login lockout state.
func (e *Engine) ResetUserPassword(username, newPassword string) error {
	canonical, _, ok := normalizeUsername(username)
	if !ok {
		return fmt.Errorf("invalid username")
	}
	if newPassword == "" {
		return fmt.Errorf("password must not be empty")
	}
	filePath := e.getUserFilePath(canonical)
	unlock := e.lockUserFile(filePath)
	defer unlock()

	rec, err := e.readUserRecordFile(filePath)
	if err != nil {
		return fmt.Errorf("user %s not found: %w", username, err)
	}
	updated, err := newUserRecord(rec.name, HashPassword(newPassword), rec.created)
	if err != nil {
		return err
	}
	updated.lastLogin = rec.lastLogin
	if err := e.Storage.Write(filePath, formatUserRecord(updated)); err != nil {
		return err
	}
	// New salt => new throttle key; also clear the previous in-memory entry.
	e.loginThrottleTable().Reset(loginThrottleKey(canonical, rec.salt))
	return nil
}

// ChangePassword updates the user's stored credential and rotates the salt.
func (e *Engine) ChangePassword(username, oldCredential, newCredential string) error {
	canonical, _, ok := normalizeUsername(username)
	if !ok {
		return fmt.Errorf("invalid username")
	}
	filePath := e.getUserFilePath(canonical)
	unlock := e.lockUserFile(filePath)
	defer unlock()

	rec, err := e.readUserRecordFile(filePath)
	if err != nil {
		return err
	}
	if !verifyUserRecord(rec, oldCredential) {
		return fmt.Errorf("invalid password")
	}
	updated, err := newUserRecord(rec.name, newCredential, rec.created)
	if err != nil {
		return err
	}
	updated.lastLogin = rec.lastLogin
	if err := e.Storage.Write(filePath, formatUserRecord(updated)); err != nil {
		return err
	}
	// Password change rotates the salt and clears failed-login throttling.
	e.loginThrottleTable().Reset(loginThrottleKey(canonical, rec.salt))
	return nil
}

func (e *Engine) userExists(username string) bool {
	canonical, _, ok := normalizeUsername(username)
	if !ok {
		return false
	}
	filePath := e.getUserFilePath(canonical)
	unlock := e.lockUserFile(filePath)
	defer unlock()
	_, err := e.readUserRecordFile(filePath)
	return err == nil
}
