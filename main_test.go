package main

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const demo = "\"## Vehicle\"\n\"Name\",\"guid\"\n\"Demo\",\"abc\"\n\"## Log\"\n\"Data\",\"Odo (km)\"\n\"2024-01-01\",\"100\"\n"

func TestStore(t *testing.T) {
	s := store{t.TempDir()}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, _ := zw.Create("vehicle-1-sync.csv")
	f.Write([]byte("\xef\xbb\xbf" + demo))
	zw.Close()
	a, err := s.add(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.add([]byte(demo))
	if err != nil || a[0] != b[0] || len(s.list()) != 1 {
		t.Fatal("dasselbe Fahrzeug muss ersetzt werden", err)
	}
	for _, bad := range []string{"", "hallo", "PK\x03\x04kaputt", "a,b\n1,2\n"} {
		if _, err := s.add([]byte(bad)); err == nil {
			t.Errorf("%q hätte abgelehnt werden müssen", bad)
		}
	}
}

func TestHandler(t *testing.T) {
	h := handler("tok", "127.0.0.1:1", store{t.TempDir()}, func() {}, func() {})
	do := func(method, host, path, body string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, c := range []struct {
		m, host, p, b string
		want          int
	}{
		{"GET", "127.0.0.1:1", "/tok/", "", 200},
		{"GET", "evil.example", "/tok/", "", 403},
		{"GET", "127.0.0.1:1", "/", "", 404},
		{"POST", "127.0.0.1:1", "/tok/backups", demo, 200},
		{"POST", "127.0.0.1:1", "/tok/backups", "x", 400},
		{"DELETE", "127.0.0.1:1", "/tok/backups/nope", "", http.StatusNotFound},
	} {
		if got := do(c.m, c.host, c.p, c.b); got != c.want {
			t.Errorf("%s %s%s: %d statt %d", c.m, c.host, c.p, got, c.want)
		}
	}
}

func TestDesign(t *testing.T) {
	dir := t.TempDir()
	do := func(method, path, body string) *httptest.ResponseRecorder {
		// Jedes Mal ein neuer Handler, wie nach einem Neustart.
		h := handler("tok", "127.0.0.1:1", store{dir}, func() {}, func() {})
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:1"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	page := func(want string) {
		t.Helper()
		if !strings.Contains(do("GET", "/tok/", "").Body.String(), `<html lang="de" data-design="`+want+`">`) {
			t.Errorf("Seite kommt nicht mit Farbschema %q", want)
		}
	}
	page("system")
	for _, d := range []string{"dark", "light", "system", "dark"} {
		if w := do("PUT", "/tok/design", d); w.Code != 200 {
			t.Fatalf("%s: %d", d, w.Code)
		}
		page(d)
	}
	for _, bad := range []string{"", "blau", `"><script>`, strings.Repeat("x", 100)} {
		if w := do("PUT", "/tok/design", bad); w.Code != 400 {
			t.Errorf("%q: %d statt 400", bad, w.Code)
		}
	}
	page("dark")
}

func TestPresence(t *testing.T) {
	quit := make(chan bool, 1)
	enter, leave := newPresence(time.Hour, 20*time.Millisecond, func() { quit <- true })
	enter()
	leave()
	enter()
	select {
	case <-quit:
		t.Fatal("beendet trotz offenem Fenster")
	case <-time.After(60 * time.Millisecond):
	}
	leave()
	select {
	case <-quit:
	case <-time.After(time.Second):
		t.Fatal("nicht beendet")
	}
}
