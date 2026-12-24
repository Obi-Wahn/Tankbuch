package main

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const demoClient = `{"installed":{"client_id":"id","client_secret":"geheim"}}`

func TestDriveClient(t *testing.T) {
	d := newDrive(store{t.TempDir()})
	for _, bad := range []string{"", "[]", "{}", `{"web":{"client_id":"a","client_secret":"b"}}`, `{"installed":{"client_id":"a"}}`} {
		if d.saveClient([]byte(bad)) == nil {
			t.Errorf("%q hätte abgelehnt werden müssen", bad)
		}
	}
	if _, err := d.begin("x"); err == nil {
		t.Error("ohne Zugangsdatei darf keine Anmeldung starten")
	}
	if err := d.saveClient([]byte(demoClient)); err != nil {
		t.Fatal(err)
	}
	if err := d.removeClient(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.client(); err == nil {
		t.Error("Zugangsdatei wurde nicht entfernt")
	}
}

func TestDriveImport(t *testing.T) {
	var challenge string
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
			if r.FormValue("code") != "gut" || r.FormValue("client_secret") != "geheim" ||
				r.FormValue("redirect_uri") != "http://127.0.0.1:1" ||
				base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
				w.WriteHeader(400)
				w.Write([]byte(`{"error":"invalid_grant","error_description":"Bad Request"}`))
				return
			}
			w.Write([]byte(`{"access_token":"at"}`))
		case "/files/demo":
			if r.Header.Get("Authorization") != "Bearer at" || r.URL.Query().Get("alt") != "media" {
				w.WriteHeader(401)
				return
			}
			w.Write([]byte(demo))
		case "/files/text":
			w.Write([]byte("hallo"))
		default:
			w.WriteHeader(404)
			w.Write([]byte(`{"error":{"code":404,"message":"File not found"}}`))
		}
	}))
	defer google.Close()

	s := store{t.TempDir()}
	d := newDrive(s)
	d.tokenURL, d.fileURL = google.URL+"/token", google.URL+"/files/"
	if err := d.saveClient([]byte(demoClient)); err != nil {
		t.Fatal(err)
	}
	h := handler("tok", "127.0.0.1:1", s, d, func() {}, func() {})
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "127.0.0.1:1"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	results, stop := d.subscribe()
	defer stop()
	for _, c := range []struct {
		query string
		ids   int
		err   string
	}{
		{"code=gut&picked_file_ids=demo", 1, ""},
		{"code=gut&picked_file_ids=text,demo", 1, "Datei 1 von 2: Das ist kein Fuelio-Backup"},
		{"code=gut&picked_file_ids=weg", 0, "File not found"},
		{"code=falsch&picked_file_ids=demo", 0, "invalid_grant"},
		{"code=gut", 0, "keine Datei ausgewählt"},
		{"error=access_denied", 0, "abgebrochen"},
	} {
		start := get("/tok/drive/start")
		to, err := url.Parse(start.Header().Get("Location"))
		if start.Code != http.StatusFound || err != nil {
			t.Fatal(start.Code, err)
		}
		q := to.Query()
		if q.Get("scope") != driveScope || q.Get("trigger_onepick") != "true" || strings.Contains(to.String(), "tok%2F") {
			t.Fatal("falsche Anfrage an Google:", to)
		}
		challenge = q.Get("code_challenge")
		back := "/?" + c.query + "&state=" + q.Get("state")
		get(back)
		res := <-results
		if len(res.IDs) != c.ids || (c.err == "") != (res.Error == "") || !strings.Contains(res.Error, c.err) {
			t.Errorf("%s: %+v", c.query, res)
		}
		if w := get(back); w.Code != 400 || !strings.Contains(w.Body.String(), "nicht mehr gültig") {
			t.Errorf("%s: Anmeldung darf nur einmal gelten", c.query)
		}
	}
	if len(s.list()) != 1 {
		t.Error("Backup wurde nicht gespeichert")
	}
	if w := get("/?code=gut&picked_file_ids=demo"); w.Code != 400 {
		t.Error("Rückkehr ohne state muss abgelehnt werden")
	}
}
