package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Stopping lets a request that is being answered finish, and only then closes the database.
func TestStoppingWaits(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	media, data := t.TempDir(), t.TempDir()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	ended := make(chan error, 1)
	go func() {
		ended <- run(ctx, media, data, "", "", addr, "", "off", "", "sandboxed", 0, false)
	}()
	up := false
	for range 100 {
		if r, err := http.Get("http://" + addr + "/api/session"); err == nil {
			r.Body.Close()
			up = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !up {
		t.Fatal("it did not start")
	}

	body, send := io.Pipe()
	answer := make(chan int, 1)
	go func() {
		r, err := http.Post("http://"+addr+"/api/setup", "application/json", body)
		if err != nil {
			t.Error(err)
			answer <- 0
			return
		}
		r.Body.Close()
		answer <- r.StatusCode
	}()
	io.WriteString(send, `{"code":"wrong",`)
	time.Sleep(200 * time.Millisecond)
	stop()
	time.Sleep(500 * time.Millisecond)
	select {
	case err := <-ended:
		t.Fatalf("it stopped in the middle of a request: %v", err)
	default:
	}
	io.WriteString(send, `"name":"a","password":"b"}`)
	send.Close()
	if c := <-answer; c != http.StatusForbidden { // which takes a look in the database
		t.Fatalf("the request got %d", c)
	}
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("it did not stop")
	}
	if _, err := os.Stat(filepath.Join(data, "storedit.db-wal")); err == nil {
		t.Fatal("the database was not closed properly")
	}
}
