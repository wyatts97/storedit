package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"storedit/internal/store"
)

const (
	cookie      = "storedit"
	staySigned  = 90 * 24 * time.Hour // counted from the last visit
	minPassword = 10
	tries       = 10 // wrong passwords from one address before it has to wait
	wait        = 10 * time.Minute
)

type user struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Admin bool   `json:"admin"`
}

type auth struct {
	mu    sync.Mutex
	seen  map[[32]byte]seen // sessions checked in the last minute
	wrong map[string]*wrong // by address
	code  string            // needed to create the first account
	hint  sync.Once
}

type seen struct {
	user user
	at   time.Time
}

type wrong struct {
	n     int
	until time.Time
}

// Checking a password takes memory on purpose, so only a few at a time.
var checking = make(chan struct{}, 2)

type userKey struct{}

func who(r *http.Request) user { u, _ := r.Context().Value(userKey{}).(user); return u }

// signedIn finds the visitor's session. Answers are remembered for a minute,
// as one screen of the library asks for dozens of pictures.
func (s *Server) signedIn(r *http.Request) (user, bool) {
	c, err := r.Cookie(cookie)
	if err != nil {
		return user{}, false
	}
	h := sha256.Sum256([]byte(c.Value))
	now := time.Now()
	s.auth.mu.Lock()
	x, ok := s.auth.seen[h]
	s.auth.mu.Unlock()
	if ok && now.Sub(x.at) < time.Minute {
		return x.user, true
	}
	var u user
	var used int64
	var on string
	err = s.Store.R.QueryRowContext(r.Context(), `SELECT u.id, u.name, u.admin, s.used, s.device FROM sessions s JOIN users u ON u.id = s.user WHERE s.hash = ?`, h[:]).
		Scan(&u.ID, &u.Name, &u.Admin, &used, &on)
	if err != nil || now.Unix()-used > int64(staySigned.Seconds()) {
		return user{}, false
	}
	if now.Unix()-used > 24*3600 || on == "" && device(r) != "" {
		if _, err := s.Store.W.ExecContext(r.Context(), `UPDATE sessions SET used = ?, device = ? WHERE hash = ?`, now.Unix(), device(r), h[:]); err != nil {
			log.Printf("session: %v", err)
		}
		s.copying.visits.Add(1)
	}
	s.auth.mu.Lock()
	if s.auth.seen == nil || len(s.auth.seen) > 10000 {
		s.auth.seen = map[[32]byte]seen{}
	}
	s.auth.seen[h] = seen{u, now}
	s.auth.mu.Unlock()
	return u, true
}

func (s *Server) forget() {
	s.auth.mu.Lock()
	s.auth.seen = nil
	s.auth.mu.Unlock()
}

// member lets only signed-in people through; admin only those who run the server.
func (s *Server) member(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.signedIn(r)
		if !ok {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "Sign in first.", http.StatusUnauthorized)
			return
		}
		s.visited(r)
		h(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
	}
}

func (s *Server) admin(h http.HandlerFunc) http.HandlerFunc {
	return s.member(func(w http.ResponseWriter, r *http.Request) {
		if !who(r).Admin {
			http.Error(w, "Only an admin can do that.", http.StatusForbidden)
			return
		}
		h(w, r)
	})
}

// Argon2id with 19 MB and 2 passes, as OWASP advises.
func hash(password string, salt []byte) string {
	k := argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
	e := base64.RawStdEncoding
	return "argon2id$19456$2$1$" + e.EncodeToString(salt) + "$" + e.EncodeToString(k)
}

func newHash(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	return hash(password, salt)
}

func matches(password, saved string) bool {
	p := strings.Split(saved, "$")
	if len(p) != 6 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(p[4])
	return err == nil && subtle.ConstantTimeCompare([]byte(hash(password, salt)), []byte(saved)) == 1
}

// A name nobody has takes as long to refuse as a wrong password.
var nobody = sync.OnceValue(func() string { return newHash(rand.Text()) })

// address is who is asking. A proxy on the same machine or network adds the visitor's own
// address at the end of X-Forwarded-For. Anyone who gets here without a proxy could make
// one up, so it counts only when there is a public address, and with it a proxy.
func (s *Server) address(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	a, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	via := r.Header.Get("X-Forwarded-For")
	if via != "" && len(s.URLs) == 0 {
		s.auth.hint.Do(func() {
			log.Print("There seems to be a proxy, but no public address is set, so wrong passwords count for all its visitors together. Set STOREDIT_URL or -url to the address people open.")
		})
		via = ""
	}
	if a = a.Unmap(); via != "" && (a.IsLoopback() || a.IsPrivate()) {
		l := strings.Split(via, ",")
		if b, err := netip.ParseAddr(strings.TrimSpace(l[len(l)-1])); err == nil {
			a = b.Unmap()
		}
	}
	if a.Is6() { // one home or server usually has a whole /64
		p, _ := a.WithZone("").Prefix(64)
		return p.String()
	}
	return a.String()
}

// guess runs check, which says whether a secret was right, and answers with
// message if it was not. An address that is wrong too often has to wait.
func (s *Server) guess(w http.ResponseWriter, r *http.Request, message string, check func() bool) bool {
	from, now := s.address(r), time.Now()
	s.auth.mu.Lock()
	if s.auth.wrong == nil {
		s.auth.wrong = map[string]*wrong{}
	}
	for k, x := range s.auth.wrong {
		if now.After(x.until) {
			delete(s.auth.wrong, k)
		}
	}
	x := s.auth.wrong[from]
	if x == nil {
		x = &wrong{until: now.Add(wait)}
		s.auth.wrong[from] = x
	}
	x.n++ // counted before checking, so that many at once do not slip through
	blocked := x.n > tries
	left := x.until.Sub(now)
	s.auth.mu.Unlock()
	if blocked {
		w.Header().Set("Retry-After", strconv.Itoa(int(left.Seconds())+1))
		http.Error(w, fmt.Sprintf("Too many wrong tries. Wait %d minutes.", int(left.Minutes())+1), http.StatusTooManyRequests)
		return false
	}
	checking <- struct{}{}
	ok := check()
	<-checking
	if !ok {
		http.Error(w, message, http.StatusForbidden)
		return false
	}
	s.auth.mu.Lock()
	x.n--
	s.auth.mu.Unlock()
	return true
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request, u user) {
	token := rand.Text() + rand.Text()
	h := sha256.Sum256([]byte(token))
	if _, err := s.Store.W.ExecContext(r.Context(), `INSERT INTO sessions (hash, user, used, device) VALUES (?, ?, ?, ?)`, h[:], u.ID, time.Now().Unix(), device(r)); err != nil {
		fail(w, err)
		return
	}
	// The browser says which address it is on, even when a proxy does not.
	secure := r.TLS != nil || strings.HasPrefix(r.Header.Get("Origin"), "https://")
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: token, Path: "/", HttpOnly: true, Secure: secure,
		SameSite: http.SameSiteLaxMode, MaxAge: 400 * 24 * 3600})
	reply(w, map[string]any{"user": u})
}

func read(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(v); err != nil {
		http.Error(w, "That request was not understood.", http.StatusBadRequest)
		return false
	}
	return true
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	if u, ok := s.signedIn(r); ok {
		reply(w, map[string]any{"user": u})
		return
	}
	n, err := s.people(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	var keys bool // whether to offer signing in with one
	if err := s.Store.R.QueryRowContext(r.Context(), `SELECT EXISTS (SELECT 1 FROM passkeys)`).Scan(&keys); err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"user": nil, "setup": n == 0, "passkeys": keys})
}

func (s *Server) people(ctx context.Context) (n int, err error) {
	err = s.Store.R.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Password string }
	if !read(w, r, &in) {
		return
	}
	var u user
	if s.guess(w, r, "That name and password do not match.", func() bool {
		saved := ""
		err := s.Store.R.QueryRowContext(r.Context(), `SELECT id, name, admin, pass FROM users WHERE name = ?`, strings.TrimSpace(in.Name)).Scan(&u.ID, &u.Name, &u.Admin, &saved)
		if err != nil {
			saved = nobody()
		}
		return matches(in.Password, saved) && err == nil
	}) {
		s.signIn(w, r, u)
	}
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookie); err == nil {
		h := sha256.Sum256([]byte(c.Value))
		if _, err := s.Store.W.ExecContext(r.Context(), `DELETE FROM sessions WHERE hash = ?`, h[:]); err != nil {
			fail(w, err)
			return
		}
		s.forget()
	}
	http.SetCookie(w, &http.Cookie{Name: cookie, Path: "/", MaxAge: -1, HttpOnly: true})
	w.WriteHeader(http.StatusNoContent)
}

// SetupCode is what the first visitor must know to create the first account.
// It is empty once there is one.
func (s *Server) SetupCode(ctx context.Context) (string, error) {
	n, err := s.people(ctx)
	if err != nil || n > 0 {
		return "", err
	}
	s.auth.mu.Lock()
	defer s.auth.mu.Unlock()
	if s.auth.code == "" {
		s.auth.code = rand.Text()[:12]
	}
	return s.auth.code, nil
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code, Name, Password string }
	if !read(w, r, &in) {
		return
	}
	code, err := s.SetupCode(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if code == "" {
		http.Error(w, "Storedit is already set up. Sign in instead.", http.StatusConflict)
		return
	}
	if !s.guess(w, r, "That setup code is not right. Copy it from the server log.", func() bool {
		return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(in.Code)), []byte(code)) == 1
	}) {
		return
	}
	u, err := addUser(r.Context(), s.Store, in.Name, in.Password, true, true)
	if err != nil {
		refuse(w, err)
		return
	}
	s.signIn(w, r, u)
}

// problem is something the person can put right.
type problem string

func (p problem) Error() string { return string(p) }

func refuse(w http.ResponseWriter, err error) {
	var p problem
	if errors.As(err, &p) {
		http.Error(w, string(p), http.StatusUnprocessableEntity)
		return
	}
	fail(w, err)
}

func checkPassword(p string) error {
	if utf8.RuneCountInString(p) < minPassword {
		return problem(fmt.Sprintf("Use a password with at least %d characters.", minPassword))
	}
	if len(p) > 1000 {
		return problem("That password is too long.")
	}
	return nil
}

func userName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 60 {
		return "", problem("Enter a name of up to 60 characters.")
	}
	return name, nil
}

const nameTaken = problem("Someone already uses that name.")

func addUser(ctx context.Context, st *store.Store, name, password string, admin, first bool) (user, error) {
	name, err := userName(name)
	if err != nil {
		return user{}, err
	}
	if err := checkPassword(password); err != nil {
		return user{}, err
	}
	u := user{Name: name, Admin: admin}
	// One statement, so two first visitors cannot both become the owner.
	err = st.W.QueryRowContext(ctx, `INSERT INTO users (name, pass, admin, created)
		SELECT ?, ?, ?, ? WHERE NOT ? OR NOT EXISTS (SELECT 1 FROM users) ON CONFLICT (name) DO NOTHING RETURNING id`,
		name, newHash(password), admin, time.Now().Unix(), first).Scan(&u.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return user{}, nameTaken
	}
	return u, err
}

// ResetPassword gives an account a new random password and signs it out everywhere. Its passkeys go as well.
func ResetPassword(ctx context.Context, st *store.Store, name string) (string, error) {
	p := strings.ToLower(rand.Text()[:16])
	var id int64
	err := st.W.QueryRowContext(ctx, `UPDATE users SET pass = ? WHERE name = ? RETURNING id`, newHash(p), name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("there is no account called %q", name)
	}
	if err == nil {
		_, err = st.W.ExecContext(ctx, `DELETE FROM sessions WHERE user = ?1; DELETE FROM passkeys WHERE user = ?1`, id)
	}
	return p, err
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Old, New string }
	if !read(w, r, &in) {
		return
	}
	u := who(r)
	var saved string
	if err := s.Store.R.QueryRowContext(r.Context(), `SELECT pass FROM users WHERE id = ?`, u.ID).Scan(&saved); err != nil {
		fail(w, err)
		return
	}
	if err := checkPassword(in.New); err != nil {
		refuse(w, err)
		return
	}
	if s.guess(w, r, "Your current password is not right.", func() bool { return matches(in.Old, saved) }) {
		s.setPassword(w, r, u.ID, in.New, false)
	}
}

// setPassword also signs the account out everywhere but here. When an admin does it for someone,
// their passkeys go too, as it may be because someone else got in.
func (s *Server) setPassword(w http.ResponseWriter, r *http.Request, id int64, password string, reset bool) {
	here := thisOne(r)
	err := s.tx(r.Context(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE users SET pass = ? WHERE id = ?`, newHash(password), id); err != nil {
			return err
		}
		if reset {
			if _, err := tx.Exec(`DELETE FROM passkeys WHERE user = ?`, id); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`DELETE FROM sessions WHERE user = ? AND hash <> ?`, id, here[:])
		return err
	})
	s.forget()
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listPeople(w http.ResponseWriter, r *http.Request) {
	list(w, r, s.Store.R, func(rows *sql.Rows) (u user, err error) { err = rows.Scan(&u.ID, &u.Name, &u.Admin); return },
		`SELECT id, name, admin FROM users ORDER BY name`)
}

func (s *Server) addPerson(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Password string
		Admin          bool
	}
	if !read(w, r, &in) {
		return
	}
	u, err := addUser(r.Context(), s.Store, in.Name, in.Password, in.Admin, false)
	if err != nil {
		refuse(w, err)
		return
	}
	reply(w, u)
}

func (s *Server) removePerson(w http.ResponseWriter, r *http.Request) {
	id := number(r, "id")
	if id == who(r).ID { // so there is always an admin left
		http.Error(w, "You cannot remove your own account.", http.StatusUnprocessableEntity)
		return
	}
	ctx := context.WithoutCancel(r.Context())
	l, err := collect(ctx, s.Store.R, scanPlace, `SELECT id, root, dir, name FROM files WHERE locked = ?`, id)
	if err != nil {
		fail(w, err)
		return
	}
	if len(l) > 0 && r.FormValue("locked") != "delete" { // nobody else can see them
		http.Error(w, "This person has files in a private or locked album. Removing the account deletes those for good.", http.StatusConflict)
		return
	}
	if err := s.dropUploads(ctx, `user = ?`, id); err != nil {
		fail(w, err)
		return
	}
	res, err := s.Store.W.ExecContext(ctx, `DELETE FROM users WHERE id = ? AND `+adminLeft, id, id)
	s.forget()
	if n := int64(0); err == nil && len(l) > 0 {
		if n, _ = res.RowsAffected(); n > 0 {
			_, _, err = s.eraseAll(ctx, l)
		}
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminLeft holds while there is an admin besides user ?. Two admins could take
// each other out at the same moment.
const adminLeft = `EXISTS (SELECT 1 FROM users WHERE admin AND id <> ?)`

// changePerson gives someone another name, or makes them an admin or not.
func (s *Server) changePerson(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string
		Admin bool
	}
	if !read(w, r, &in) {
		return
	}
	name, err := userName(in.Name)
	if err != nil {
		refuse(w, err)
		return
	}
	id := number(r, "id")
	if id == who(r).ID && !in.Admin {
		refuse(w, problem("You cannot take the admin right from yourself. Another admin can."))
		return
	}
	err = s.tx(r.Context(), func(tx *sql.Tx) error {
		var was string
		if err := tx.QueryRow(`SELECT name FROM users WHERE id = ?`, id).Scan(&was); err != nil {
			return err
		}
		var taken bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM users WHERE name = ? AND id <> ?)`, name, id).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return nameTaken
		}
		res, err := tx.Exec(`UPDATE users SET name = ?, admin = ? WHERE id = ? AND (? OR `+adminLeft+`)`, name, in.Admin, id, in.Admin, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return problem("There has to be an admin.")
		}
		// What they made says who made it.
		if _, err = tx.Exec(`UPDATE edits SET by = ? WHERE by = ?`, name, was); err == nil {
			_, err = tx.Exec(`UPDATE shares SET by = ? WHERE owner = ?`, name, id)
		}
		return err
	})
	s.forget()
	if err != nil {
		refuse(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Devices

// device says what someone is signed in on: Chrome on Windows.
func device(r *http.Request) string {
	agent := r.UserAgent()
	first := func(l ...string) string { // of pairs: what to look for, and what it is called
		for n := 0; n < len(l); n += 2 {
			if strings.Contains(agent, l[n]) {
				return l[n+1]
			}
		}
		return ""
	}
	browser := first("Edg", "Edge", "OPR/", "Opera", "SamsungBrowser", "Samsung Internet", "Firefox/", "Firefox", "FxiOS", "Firefox", "CriOS", "Chrome", "Chrome/", "Chrome", "Safari/", "Safari")
	on := first("iPhone", "iPhone", "iPad", "iPad", "Android", "Android", "Windows", "Windows", "Macintosh", "Mac", "CrOS", "Chromebook", "Linux", "Linux")
	if browser == "" || on == "" {
		return browser + on
	}
	return browser + " on " + on
}

// thisOne is the session of whoever asks.
func thisOne(r *http.Request) (h [32]byte) {
	if c, err := r.Cookie(cookie); err == nil {
		h = sha256.Sum256([]byte(c.Value))
	}
	return
}

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	type signed struct {
		ID   string `json:"id"`
		Name string `json:"name"` // empty if it is not known
		Used int64  `json:"used"` // to the day
		Here bool   `json:"here"`
	}
	here := thisOne(r)
	list(w, r, s.Store.R, func(rows *sql.Rows) (x signed, err error) { err = rows.Scan(&x.ID, &x.Name, &x.Used, &x.Here); return },
		`SELECT substr(hex(hash), 1, 16), device, used, hash = ?1 FROM sessions WHERE user = ?2 AND used > ?3 ORDER BY hash = ?1 DESC, used DESC`,
		here[:], who(r).ID, time.Now().Add(-staySigned).Unix())
}

// removeDevice signs someone out on one of their devices, or on all but this one.
func (s *Server) removeDevice(w http.ResponseWriter, r *http.Request) {
	here := thisOne(r)
	s.exec(w, r, `DELETE FROM sessions WHERE user = ?1 AND CASE WHEN ?2 = '' THEN hash <> ?3 ELSE substr(hex(hash), 1, 16) = ?2 END`, who(r).ID, r.PathValue("id"), here[:])
	s.forget()
}

func (s *Server) resetPerson(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if !read(w, r, &in) {
		return
	}
	if err := checkPassword(in.Password); err != nil {
		refuse(w, err)
		return
	}
	s.setPassword(w, r, number(r, "id"), in.Password, true)
}
