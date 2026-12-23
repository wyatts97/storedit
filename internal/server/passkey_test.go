package server

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// key is a made-up device with one passkey.
type key struct {
	t      *testing.T
	id     []byte
	secret crypto.Signer
	site   string // what the device says
	origin string // what the browser says
	flags  byte
	count  uint32
}

func (k *key) says(kind string, challenge any) (client, data []byte) {
	given, err := base64.StdEncoding.DecodeString(challenge.(string))
	if err != nil {
		k.t.Fatal(err)
	}
	client, _ = json.Marshal(map[string]any{"type": kind, "challenge": base64.RawURLEncoding.EncodeToString(given), "origin": k.origin, "crossOrigin": false})
	h := sha256.Sum256([]byte(k.site))
	return client, binary.BigEndian.AppendUint32(append(h[:], k.flags), k.count)
}

func body(v map[string]any) string { b, _ := json.Marshal(v); return string(b) }

func (k *key) create(challenge any) string {
	client, data := k.says("webauthn.create", challenge)
	data[32] |= attached
	data = append(data, make([]byte, 16)...)
	data = append(binary.BigEndian.AppendUint16(data, uint16(len(k.id))), k.id...)
	der, err := x509.MarshalPKIXPublicKey(k.secret.Public())
	if err != nil {
		k.t.Fatal(err)
	}
	return body(map[string]any{"client": client, "data": append(data, "the key again"...), "key": der})
}

func (k *key) get(challenge any) string {
	client, data := k.says("webauthn.get", challenge)
	c := sha256.Sum256(client)
	h := sha256.Sum256(append(append([]byte{}, data...), c[:]...))
	sig, err := k.secret.Sign(rand.Reader, h[:], crypto.SHA256)
	if err != nil {
		k.t.Fatal(err)
	}
	return body(map[string]any{"id": k.id, "client": client, "data": data, "signature": sig})
}

func TestPasskeys(t *testing.T) {
	h, s, _ := start(t)
	s.URLs = []string{"https://media.example.com"}
	sam, kim := locker{t, h.URL + "/api/", member(t, h.URL, "Sam")}, locker{t, h.URL + "/api/", member(t, h.URL, "Kim")}
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	good := key{t: t, id: []byte("sam's phone"), secret: ec, site: "media.example.com", origin: "https://media.example.com", flags: present | verified}
	begin := func(p locker) any {
		t.Helper()
		return decode(t, p.ok("POST", "passkeys/start", `{"password":"only for tests"}`))["challenge"]
	}
	if c, _ := sam.do("POST", "passkeys/start", `{"password":"wrong"}`); c != 403 {
		t.Fatalf("adding one with a wrong password gave %d", c)
	}
	open := func() string { _, b, _ := do(t, "GET", h.URL+"/api/session", "", "Cookie", ""); return b }
	if !strings.Contains(open(), `"passkeys":false`) {
		t.Fatalf("before there are any: %s", open())
	}

	bad := func(change func(*key)) key { k := good; change(&k); return k }
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	for name, k := range map[string]key{
		"another site":         bad(func(k *key) { k.origin, k.site = "https://evil.example.com", "evil.example.com" }),
		"a site that lies":     bad(func(k *key) { k.site = "example.com" }),
		"plain http":           bad(func(k *key) { k.origin = h.URL }),
		"nobody touched it":    bad(func(k *key) { k.flags = verified }),
		"it did not check who": bad(func(k *key) { k.flags = present }),
		"another kind of key":  bad(func(k *key) { k.secret = p384 }),
		"no id":                bad(func(k *key) { k.id = nil }),
	} {
		if c, b := sam.do("POST", "passkeys", k.create(begin(sam))); c != 422 {
			t.Errorf("%s gave %d %s", name, c, b)
		}
	}
	if c, _ := sam.do("POST", "passkeys", good.create(begin(kim))); c != 422 {
		t.Errorf("Kim's challenge for Sam gave %d", c)
	}
	made := good.create(begin(sam))
	sam.ok("POST", "passkeys", made)
	if c, _ := sam.do("POST", "passkeys", made); c != 422 {
		t.Errorf("the same answer twice gave %d", c)
	}
	if c, _ := kim.do("POST", "passkeys", good.create(begin(kim))); c != 422 {
		t.Errorf("Sam's passkey for Kim gave %d", c)
	}
	if !strings.Contains(open(), `"passkeys":true`) {
		t.Error("the page does not know there are passkeys")
	}

	ask := func() any {
		t.Helper()
		_, b, _ := do(t, "POST", h.URL+"/api/passkey/start", "", "Cookie", "")
		return decode(t, b)["challenge"]
	}
	in := func(body string) (int, string, string) {
		t.Helper()
		c, b, head := do(t, "POST", h.URL+"/api/passkey", body, "Cookie", "", "Origin", "https://media.example.com", "Sec-Fetch-Site", "same-origin")
		return c, b, head.Get("Set-Cookie")
	}
	enter := func(k key, want int, what string) {
		t.Helper()
		if c, b, set := in(k.get(ask())); c != want || (set != "") != (want == 200) {
			t.Errorf("%s gave %d %s", what, c, b)
		}
	}
	once := good.get(ask())
	if c, b, set := in(once); c != 200 || !strings.Contains(b, `"name":"Sam"`) || !strings.Contains(set, "Secure") {
		t.Fatalf("signing in gave %d %s", c, b)
	}
	if c, _, _ := in(once); c != 422 {
		t.Errorf("signing in twice with one answer gave %d", c)
	}
	if c, _, _ := in(good.get(begin(sam))); c != 422 {
		t.Errorf("a challenge for adding one gave %d", c)
	}
	thief, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	enter(bad(func(k *key) { k.secret = thief }), 403, "another secret")
	enter(bad(func(k *key) { k.id = []byte("nobody's") }), 403, "an unknown passkey")
	enter(bad(func(k *key) { k.site, k.origin = "evil.example.com", "https://evil.example.com" }), 422, "another site")
	enter(bad(func(k *key) { k.flags = present }), 422, "one that did not check who")

	// A counter only goes up.
	enter(bad(func(k *key) { k.count = 5 }), 200, "counting")
	enter(bad(func(k *key) { k.count = 5 }), 403, "a copy of the device")
	enter(good, 403, "a counter that went back")
	enter(bad(func(k *key) { k.count = 6 }), 200, "counting on")

	// An older key kind, as Windows makes them.
	old, _ := rsa.GenerateKey(rand.Reader, 2048)
	pc := bad(func(k *key) { k.secret, k.id = old, []byte("pc") })
	sam.ok("POST", "passkeys", pc.create(begin(sam)))
	enter(pc, 200, "an RSA key")

	var l []map[string]any
	json.Unmarshal([]byte(sam.ok("GET", "passkeys", "")), &l)
	if len(l) != 2 || l[0]["site"] != "media.example.com" || l[0]["used"] == 0.0 {
		t.Fatalf("Sam's passkeys: %v", l)
	}
	kim.ok("DELETE", fmt.Sprintf("passkeys/%v", l[0]["id"]), "")
	enter(pc, 200, "after Kim removed Sam's")
	sam.ok("DELETE", fmt.Sprintf("passkeys/%v", l[0]["id"]), "")
	enter(pc, 403, "a removed one")

	// Changing one's password keeps them. An admin setting it anew does not.
	sam.ok("PUT", "password", `{"old":"only for tests","new":"only for tests 2"}`)
	enter(bad(func(k *key) { k.count = 7 }), 200, "after a new password")
	var id int64
	s.Store.R.QueryRow(`SELECT id FROM users WHERE name = 'Sam'`).Scan(&id)
	if c, _, _ := do(t, "PUT", fmt.Sprintf("%s/api/people/%d/password", h.URL, id), `{"password":"only for tests 3"}`); c != 204 {
		t.Fatalf("an admin's reset gave %d", c)
	}
	enter(bad(func(k *key) { k.count = 8 }), 403, "after an admin's reset")
}
