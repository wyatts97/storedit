package main

import (
	"bytes"
	"os"
	"testing"
)

func TestTheListIsUpToDate(t *testing.T) {
	want, err := collect("../..")
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../web/licences/go.txt")
	if err != nil || !bytes.Equal(bytes.ReplaceAll(got, []byte("\r"), nil), want) {
		t.Fatalf("go.mod changed (%v). Run: go run ./cmd/licences > web/licences/go.txt", err)
	}
}
