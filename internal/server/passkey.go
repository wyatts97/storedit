package server

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Passkeys: signing in with a fingerprint, a face or a security key. The device keeps a secret
// key and signs a challenge with it, and the server has only the public one. A passkey works on
// the site it was made on and nowhere else, so a copy of the page gets nothing from it.
//
//	POST   /api/passkey/start    ->  {challenge}. No account is needed
//	POST   /api/passkey          {id, client, data, signature}: signs in
//	GET    /api/passkeys         ->  one's own
//	POST   /api/passkeys/start   {password}  ->  what the browser needs to make one
//	POST   /api/passkeys         {client, data, key}
//	DELETE /api/passkeys/{id}
//
// Only what Storedit uses of WebAuthn is here. The browser takes the public key out of the
// device's answer itself, so there is nothing to unpack. Where a device comes from is not
// asked: that is for companies who hand them out.

const challengeLasts = 5 * time.Minute

type challenges struct {
	mu   sync.Mutex
	key  []byte
	used map[string]time.Time
}

// newChallenge makes something to sign for one purpose. It holds its own time and a mark that
// only this server can make, so that asking for many of them takes no memory.
func (c *challenges) newChallenge(purpose string) []byte {
	b := make([]byte, 16, 56)
	rand.Read(b)
	b = binary.BigEndian.AppendUint64(b, uint64(time.Now().Unix()))
	return append(b, c.mark(b, purpose)...)
}

func (c *challenges) mark(b []byte, purpose string) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.key == nil {
		c.key = make([]byte, 32)
		rand.Read(c.key)
	}
	m := hmac.New(sha256.New, c.key)
	m.Write(b)
	m.Write([]byte(purpose))
	return m.Sum(nil)
}

// take says whether a challenge was made here for this purpose, a short while ago, and not used yet.
func (c *challenges) take(b []byte, purpose string) bool {
	if len(b) != 56 || !hmac.Equal(b[24:], c.mark(b[:24], purpose)) {
		return false
	}
	now, made := time.Now(), time.Unix(int64(binary.BigEndian.Uint64(b[16:])), 0)
	if now.Sub(made) > challengeLasts {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, t := range c.used {
		if now.Sub(t) > challengeLasts {
			delete(c.used, k)
		}
	}
	if _, again := c.used[string(b)]; again {
		return false
	}
	if c.used == nil {
		c.used = map[string]time.Time{}
	}
	c.used[string(b)] = made
	return true
}

const badPasskey = problem("The passkey did not work. Try again.")

// client checks what the browser says it asked the device for, and returns the site.
func (s *Server) client(r *http.Request, b []byte, kind, purpose string) (site string, err error) {
	var c struct {
		Type, Challenge, Origin string
		CrossOrigin             bool
	}
	if json.Unmarshal(b, &c) != nil || c.Type != kind || c.CrossOrigin {
		return "", badPasskey
	}
	u, err := url.Parse(c.Origin)
	if err != nil || !slices.Contains(s.URLs, c.Origin) && !strings.EqualFold(u.Host, r.Host) {
		return "", problem("Storedit does not know the address " + c.Origin + ". Set it as the public address on the server (STOREDIT_URL).")
	}
	if u.Scheme != "https" && u.Hostname() != "localhost" {
		return "", problem("Passkeys need an https address.")
	}
	given, err := base64.RawURLEncoding.DecodeString(c.Challenge)
	if err != nil || !s.challenges.take(given, purpose) {
		return "", problem("That took too long. Try again.")
	}
	return u.Hostname(), nil
}

// Of what a device answers: 32 bytes for the site, one of flags, four of a counter, and with a
// new passkey 16 for its make, two for the length of its id, and the id.
const (
	present  = 1 << 0 // someone touched the device
	verified = 1 << 2 // and it knows who, by a finger, a face or a code
	attached = 1 << 6 // a new passkey follows
)

func deviceData(b []byte, site string) (flags byte, count uint32, err error) {
	h := sha256.Sum256([]byte(site))
	if len(b) < 37 || subtle.ConstantTimeCompare(b[:32], h[:]) != 1 || b[32]&present == 0 {
		return 0, 0, badPasskey
	}
	if b[32]&verified == 0 {
		return 0, 0, problem("Your device did not check who you are. Set up a PIN, a fingerprint or a face on it first.")
	}
	return b[32], binary.BigEndian.Uint32(b[33:]), nil
}

// signedBy says whether a signature was made with the secret half of a public key.
func signedBy(der, data, signature []byte) bool {
	k, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return false
	}
	h := sha256.Sum256(data)
	switch k := k.(type) {
	case *ecdsa.PublicKey:
		return ecdsa.VerifyASN1(k, h[:], signature)
	case *rsa.PublicKey:
		return rsa.VerifyPKCS1v15(k, crypto.SHA256, h[:], signature) == nil
	}
	return false
}

// usable says whether a key is of a kind Storedit asked for: ES256 or RS256.
func usable(der []byte) bool {
	k, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return false
	}
	switch k := k.(type) {
	case *ecdsa.PublicKey:
		return k.Curve == elliptic.P256()
	case *rsa.PublicKey:
		return k.N.BitLen() >= 2048 && k.N.BitLen() <= 8192
	}
	return false
}

func (s *Server) passkeyStart(w http.ResponseWriter, r *http.Request) {
	reply(w, map[string]any{"challenge": s.challenges.newChallenge("in")})
}

func (s *Server) passkeyIn(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID, Client, Data, Signature []byte }
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if !read(w, r, &in) {
		return
	}
	site, err := s.client(r, in.Client, "webauthn.get", "in")
	var count uint32
	if err == nil {
		_, count, err = deviceData(in.Data, site)
	}
	if err != nil {
		refuse(w, err)
		return
	}
	var u user
	if !s.guess(w, r, "Storedit does not know this passkey. Sign in with your password.", func() bool {
		var id int64
		var key []byte
		if err := s.Store.R.QueryRowContext(r.Context(), `SELECT p.id, p.key, u.id, u.name, u.admin FROM passkeys p JOIN users u ON u.id = p.user WHERE p.cred = ? AND p.site = ?`, in.ID, site).
			Scan(&id, &key, &u.ID, &u.Name, &u.Admin); err != nil {
			return false
		}
		h := sha256.Sum256(in.Client)
		if !signedBy(key, append(slices.Clone(in.Data), h[:]...), in.Signature) {
			return false
		}
		// A counter that does not go up means there are two of a device that cannot be copied.
		// Those that can be, as most phones make them, always say 0.
		res, err := s.Store.W.ExecContext(r.Context(), `UPDATE passkeys SET count = ?1, used = unixepoch() WHERE id = ?2 AND (count < ?1 OR count = 0 AND ?1 = 0)`, count, id)
		if err != nil {
			return false
		}
		n, _ := res.RowsAffected()
		return n == 1
	}) {
		return
	}
	s.signIn(w, r, u)
}

func (s *Server) listPasskeys(w http.ResponseWriter, r *http.Request) {
	type passkey struct {
		ID   int64  `json:"id"`
		Name string `json:"name"` // what it was made on
		Site string `json:"site"`
		Made int64  `json:"made"`
		Used int64  `json:"used"` // 0 for never
	}
	list(w, r, s.Store.R, func(rows *sql.Rows) (x passkey, err error) {
		err = rows.Scan(&x.ID, &x.Name, &x.Site, &x.Made, &x.Used)
		return
	}, `SELECT id, name, site, made, used FROM passkeys WHERE user = ? ORDER BY id DESC`, who(r).ID)
}

func adding(u user) string { return "add:" + strconv.FormatInt(u.ID, 10) }

// newPasskey asks for the password, so that nobody adds one of theirs at an unlocked screen.
func (s *Server) newPasskey(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if !read(w, r, &in) {
		return
	}
	u, saved := who(r), ""
	if err := s.Store.R.QueryRowContext(r.Context(), `SELECT pass FROM users WHERE id = ?`, u.ID).Scan(&saved); err != nil {
		fail(w, err)
		return
	}
	if !s.guess(w, r, "Your password is not right.", func() bool { return matches(in.Password, saved) }) {
		return
	}
	have, err := collect(r.Context(), s.Store.R, one[[]byte], `SELECT cred FROM passkeys WHERE user = ?`, u.ID)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"challenge": s.challenges.newChallenge(adding(u)), "user": []byte(fmt.Sprintf("storedit-%d", u.ID)), "have": have})
}

func (s *Server) addPasskey(w http.ResponseWriter, r *http.Request) {
	var in struct{ Client, Data, Key []byte }
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if !read(w, r, &in) {
		return
	}
	u := who(r)
	site, err := s.client(r, in.Client, "webauthn.create", adding(u))
	if err != nil {
		refuse(w, err)
		return
	}
	flags, count, err := deviceData(in.Data, site)
	if err != nil {
		refuse(w, err)
		return
	}
	rest := in.Data[37:]
	if flags&attached == 0 || len(rest) < 18 || !usable(in.Key) {
		refuse(w, badPasskey)
		return
	}
	n := int(binary.BigEndian.Uint16(rest[16:]))
	if n == 0 || n > 1023 || len(rest) < 18+n {
		refuse(w, badPasskey)
		return
	}
	res, err := s.Store.W.ExecContext(r.Context(), `INSERT INTO passkeys (user, cred, key, site, count, name, made) VALUES (?, ?, ?, ?, ?, ?, unixepoch()) ON CONFLICT (cred) DO NOTHING`,
		u.ID, bytes.Clone(rest[18:18+n]), in.Key, site, count, device(r))
	if err != nil {
		fail(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		refuse(w, problem("This passkey is already here."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) removePasskey(w http.ResponseWriter, r *http.Request) {
	s.exec(w, r, `DELETE FROM passkeys WHERE id = ? AND user = ?`, number(r, "id"), who(r).ID)
}
