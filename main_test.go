package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"time"
)

const demo = "\"## Vehicle\"\n\"Name\",\"guid\"\n\"Demo\",\"abc\"\n\"## Log\"\n\"Data\",\"Odo (km)\"\n\"2024-01-01\",\"100\"\n"

func TestStore(t *testing.T) {
	s := &store{dir: t.TempDir()}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, _ := zw.Create("vehicle-1-sync.csv")
	f.Write([]byte("\xef\xbb\xbf" + demo))
	zw.Close()
	a, err := s.add(buf.Bytes(), false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.add([]byte(demo), false)
	if err != nil || a[0] != b[0] || len(s.list()) != 1 {
		t.Fatal("dasselbe Fahrzeug muss ersetzt werden", err)
	}
	for _, bad := range []string{"", "hallo", "PK\x03\x04kaputt", "a,b\n1,2\n"} {
		if _, err := s.add([]byte(bad), false); err == nil {
			t.Errorf("%q hätte abgelehnt werden müssen", bad)
		}
	}
}

func TestKeepNewer(t *testing.T) {
	csv := func(day, updated string) string {
		return "\"## Vehicle\"\n\"Name\",\"guid\",\"lastupdated\"\n\"Demo\",\"abc\",\"5\"\n\"## Log\"\n\"Data\",\"Odo (km)\",\"lastupdated\"\n\"" + day + "\",\"100\",\"" + updated + "\"\n"
	}
	for _, c := range []struct {
		name, first, second string
		replaced            bool
	}{
		{"neuer", csv("2024-01-01", "10"), csv("2024-02-01", "20"), true},
		{"älter", csv("2024-02-01", "20"), csv("2024-01-01", "10"), false},
		{"Zahl statt Text vergleichen", csv("2024-01-01", "9"), csv("2024-01-01", "10"), true},
		{"alter Eintrag später geändert", csv("2024-02-01", "10"), csv("2024-01-01", "20"), true},
		{"gleich alt", csv("2024-01-01", "10"), csv("2024-01-01", "10") + "\n", true},
		{"ohne Änderungszeiten, älter", csv("2024-02-01", ""), csv("2024-01-01", ""), false},
	} {
		h := handler("tok", "127.0.0.1:1", &store{dir: t.TempDir()}, func() {}, func() {})
		do := func(method, path, body string) string {
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			r.Host = "127.0.0.1:1"
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 200 {
				t.Fatalf("%s: %s %s: %d", c.name, method, path, w.Code)
			}
			return w.Body.String()
		}
		stored := func() string {
			var l []backup
			if err := json.Unmarshal([]byte(do("GET", "/tok/backups", "")), &l); err != nil || len(l) != 1 {
				t.Fatalf("%s: %d Fahrzeuge statt 1, %v", c.name, len(l), err)
			}
			return l[0].CSV
		}
		do("POST", "/tok/backups?newer", c.first)
		do("POST", "/tok/backups?newer", c.second)
		if got := stored() == c.second; got != c.replaced {
			t.Errorf("%s: ersetzt=%v, erwartet %v", c.name, got, c.replaced)
		}
		// Eine einzeln geöffnete Datei gilt immer.
		do("POST", "/tok/backups", c.first)
		if stored() != c.first {
			t.Errorf("%s: einzeln geöffnete Datei wurde nicht übernommen", c.name)
		}
	}
}

func TestParallel(t *testing.T) {
	// Unterschiedlich lang, damit eine vermischte Datei auffällt.
	csv := func(updated string, rows int) string {
		return "\"## Vehicle\"\n\"Name\",\"guid\"\n\"Demo\",\"abc\"\n\"## Log\"\n\"Data\",\"Odo (km)\",\"lastupdated\"\n" + strings.Repeat("\"2024-01-01\",\"100\",\""+updated+"\"\n", rows)
	}
	older, newer := csv("10", 1500), csv("20", 1400)
	for range 100 {
		s := &store{dir: t.TempDir()}
		var wg sync.WaitGroup
		for _, b := range []string{older, newer, older, newer} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := s.add([]byte(b), true); err != nil {
					t.Error(err)
				}
				s.list()
			}()
		}
		wg.Wait()
		if l := s.list(); len(l) != 1 || l[0].CSV != newer {
			t.Fatal("nach gleichzeitigem Speichern muss der neuere Stand unversehrt übrig bleiben")
		}
		if left, _ := filepath.Glob(filepath.Join(s.dir, "*.tmp")); len(left) > 0 {
			t.Fatalf("Zwischendateien bleiben liegen: %v", left)
		}
	}
}

// Ohne gemeinsames mu, wie bei zwei gestarteten Programmen: Welcher Stand
// gewinnt, ist offen, aber die Datei muss immer eine der beiden sein.
func TestWriteFileParallel(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.csv")
	a, b := strings.Repeat("a", 30000), strings.Repeat("b", 20000)
	for range 200 {
		var wg sync.WaitGroup
		for _, c := range []string{a, b} {
			wg.Add(1)
			go func() { defer wg.Done(); writeFile(p, []byte(c)) }()
		}
		wg.Wait()
		if got, err := os.ReadFile(p); err != nil || string(got) != a && string(got) != b {
			t.Fatalf("Datei fehlt oder ist vermischt: %d Bytes, %v", len(got), err)
		}
	}
}

func TestPictures(t *testing.T) {
	h := handler("tok", "127.0.0.1:1", &store{dir: t.TempDir()}, func() {}, func() {})
	do := func(method, path, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:1"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d statt %d", method, path, w.Code, want)
		}
		return strings.TrimSpace(w.Body.String())
	}
	car := func(guid, picture string) string {
		b := strings.Replace(demo, "abc", guid, 1) + "\"## Pictures\"\n\"Filename\",\"Type\"\n\"" + picture + "\",\"1\"\n"
		var got struct{ IDs []string }
		json.Unmarshal([]byte(do("POST", "/tok/backups", b, 200)), &got)
		return got.IDs[0]
	}
	a := car("a", "a.jpg")
	car("b", "b.JPG")
	if got := do("GET", "/tok/pictures", "", 200); got != "[]" {
		t.Errorf("Fotos am Anfang: %s", got)
	}
	do("PUT", "/tok/pictures/a.jpg", "Bild A", 200)
	do("PUT", "/tok/pictures/b.JPG", "Bild B", 200)
	if got := do("GET", "/tok/pictures/a.jpg", "", 200); got != "Bild A" {
		t.Errorf("Foto kommt verändert zurück: %q", got)
	}
	for _, bad := range []string{"x.html", ".jpg", "..%2Fx.jpg", "..%5Cx.jpg", "C:x.jpg"} {
		do("PUT", "/tok/pictures/"+bad, "x", 400)
		do("GET", "/tok/pictures/"+bad, "", 404)
	}
	do("DELETE", "/tok/backups/"+a, "", 200)
	if got := do("GET", "/tok/pictures", "", 200); got != `["b.JPG"]` {
		t.Errorf("nach dem Entfernen darf nur das Foto des anderen Fahrzeugs bleiben: %s", got)
	}
}

func TestHandler(t *testing.T) {
	h := handler("tok", "127.0.0.1:1", &store{dir: t.TempDir()}, func() {}, func() {})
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
		h := handler("tok", "127.0.0.1:1", &store{dir: dir}, func() {}, func() {})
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

func TestVersionText(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("MEZ", 3600)
	defer func() { time.Local = old }()
	build := func(version, revision, modified string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: version}, Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: revision},
			{Key: "vcs.time", Value: "2026-12-24T23:30:00Z"},
			{Key: "vcs.modified", Value: modified},
		}}
	}
	const rev = "0123456789abcdef"
	for _, c := range []struct {
		version string
		info    *debug.BuildInfo
		want    string
	}{
		{"v1.2.3", build("(devel)", rev, "false"), "Version 1.2.3"},
		{"", build("v1.2.3", rev, "false"), "Version 1.2.3"},
		{"", build("(devel)", rev, "false"), "Entwicklungsstand 0123456 vom 25.12.2026, 00:30 Uhr"},
		{"", build("v1.2.4-0.20261224233000-0123456789ab", rev, "false"), "Entwicklungsstand 0123456 vom 25.12.2026, 00:30 Uhr"},
		{"", build("v1.2.3+dirty", rev, "true"), "Entwicklungsstand 0123456 vom 25.12.2026, 00:30 Uhr, mit lokalen Änderungen"},
		{"", &debug.BuildInfo{}, "Version unbekannt"},
		{"", nil, "Version unbekannt"},
	} {
		if got := versionText(c.version, c.info); got != c.want {
			t.Errorf("%q statt %q", got, c.want)
		}
	}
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
