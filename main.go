// Tankbuch: zeigt Backups der Android-App Fuelio an.
// Startet einen nur lokal erreichbaren Webserver und öffnet ein App-Fenster.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed index.html
var indexHTML []byte

const maxSize = 64 << 20

// version setzt GitHub beim Bauen eines Releases auf dessen Tag.
var version string

var releasePattern = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// versionText beschreibt, welcher Stand läuft: die Version eines Releases,
// sonst den Commit, den Go beim Bauen in einem Git-Klon selbst einträgt.
func versionText(version string, info *debug.BuildInfo) string {
	if info == nil {
		info = &debug.BuildInfo{}
	}
	if version == "" && releasePattern.MatchString(info.Main.Version) {
		version = info.Main.Version
	}
	if version != "" {
		return "Version " + strings.TrimPrefix(version, "v")
	}
	set := map[string]string{}
	for _, s := range info.Settings {
		set[s.Key] = s.Value
	}
	rev := set["vcs.revision"]
	if rev == "" {
		return "Version unbekannt"
	}
	text := "Entwicklungsstand " + rev[:min(7, len(rev))]
	if t, err := time.Parse(time.RFC3339, set["vcs.time"]); err == nil {
		text += " vom " + t.Local().Format("02.01.2006, 15:04 Uhr")
	}
	if set["vcs.modified"] == "true" {
		text += ", mit lokalen Änderungen"
	}
	return text
}

type backup struct {
	ID    string `json:"id"`
	Saved int64  `json:"saved"`
	CSV   string `json:"csv"`
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

// Nur einfache Dateinamen mit Bildendung, damit kein Pfad aus dem Ordner führt.
var picturePattern = regexp.MustCompile(`(?i)^[a-z0-9_][a-z0-9_.-]{0,199}\.(jpe?g|png|webp)$`)

// extract liefert alle Fuelio-CSVs aus einer ZIP- oder CSV-Datei.
func extract(data []byte) ([][]byte, error) {
	var out [][]byte
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, fmt.Errorf("ZIP-Datei ist beschädigt: %w", err)
		}
		left := int64(maxSize)
		for _, f := range zr.File {
			if !strings.EqualFold(filepath.Ext(f.Name), ".csv") {
				continue
			}
			r, err := f.Open()
			if err != nil {
				return nil, fmt.Errorf("ZIP-Datei lässt sich nicht lesen: %w", err)
			}
			b, err := io.ReadAll(io.LimitReader(r, left+1))
			r.Close()
			if err != nil {
				return nil, fmt.Errorf("ZIP-Datei ist beschädigt: %w", err)
			}
			if left -= int64(len(b)); left < 0 {
				return nil, errors.New("Die Datei ist zu groß.")
			}
			out = append(out, b)
		}
	} else {
		out = append(out, data)
	}
	var valid [][]byte
	for _, b := range out {
		b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
		if _, err := vehicleID(b); err == nil {
			valid = append(valid, b)
		}
	}
	if len(valid) == 0 {
		return nil, errors.New("Das ist kein Fuelio-Backup: Die Abschnitte „Vehicle“ und „Log“ fehlen.")
	}
	return valid, nil
}

// vehicleID bildet aus der Fahrzeug-Kennung im Backup einen Dateinamen,
// damit ein neueres Backup desselben Autos das ältere ersetzt.
func vehicleID(b []byte) (string, error) {
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	section := ""
	var head []string
	key, hasLog := "", false
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		if strings.HasPrefix(rec[0], "## ") {
			section, head = strings.TrimSpace(rec[0][3:]), nil
			hasLog = hasLog || section == "Log"
			continue
		}
		if section != "Vehicle" {
			continue
		}
		if head == nil {
			head = rec
			continue
		}
		if key == "" {
			key = "name:" + rec[0]
			for i, h := range head {
				if h == "guid" && i < len(rec) && rec[i] != "" {
					key = rec[i]
				}
			}
		}
	}
	if key == "" || !hasLog {
		return "", errors.New("kein Fuelio-Backup")
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:8]), nil
}

// stand sagt, wie aktuell ein Backup ist: die jüngste Änderung laut Fuelio und
// das Datum der letzten Tankung für ältere Backups ohne Änderungszeiten.
type stand struct {
	updated int64
	filled  string
}

func (a stand) before(b stand) bool {
	if a.updated != b.updated {
		return a.updated < b.updated
	}
	return a.filled < b.filled
}

func standOf(b []byte) (st stand) {
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	section, col := "", -1
	head := false
	for {
		rec, err := r.Read()
		if err != nil {
			return st
		}
		if strings.HasPrefix(rec[0], "## ") {
			section, col, head = strings.TrimSpace(rec[0][3:]), -1, true
			continue
		}
		if head {
			col, head = slices.Index(rec, "lastupdated"), false
			continue
		}
		if col >= 0 && col < len(rec) {
			if n, err := strconv.ParseInt(rec[col], 10, 64); err == nil {
				st.updated = max(st.updated, n)
			}
		}
		if section == "Log" {
			st.filled = max(st.filled, rec[0])
		}
	}
}

// store verwaltet die gemerkten Dateien. mu lässt Anfragen nacheinander darauf
// zugreifen, weil der Webserver sie gleichzeitig bearbeitet.
type store struct {
	dir string
	mu  sync.Mutex
}

// writeFile ersetzt p erst, wenn der neue Inhalt vollständig geschrieben ist.
// Der eindeutige Zwischenname hält auch zwei laufende Programme auseinander.
func writeFile(p string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(p), ".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), p)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// add merkt sich die Backups aus data. Mit keepNewer bleibt ein schon
// gemerktes Backup desselben Fahrzeugs erhalten, wenn es aktueller ist.
func (s *store) add(data []byte, keepNewer bool) ([]string, error) {
	files, err := extract(data)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	var ids []string
	for _, b := range files {
		id, _ := vehicleID(b)
		p := filepath.Join(s.dir, id+".csv")
		if keepNewer {
			if old, err := os.ReadFile(p); err == nil && standOf(b).before(standOf(old)) {
				ids = append(ids, id)
				continue
			}
		}
		if err := writeFile(p, b); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (s *store) list() []backup {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

// read ist list für Aufrufer, die mu schon halten.
func (s *store) read() []backup {
	out := []backup{}
	paths, _ := filepath.Glob(filepath.Join(s.dir, "*.csv"))
	for _, p := range paths {
		id := strings.TrimSuffix(filepath.Base(p), ".csv")
		st, err := os.Stat(p)
		if err != nil || !idPattern.MatchString(id) {
			continue
		}
		if b, err := os.ReadFile(p); err == nil {
			out = append(out, backup{id, st.ModTime().UnixMilli(), string(b)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Saved > out[j].Saved })
	return out
}

func (s *store) pictureDir() string { return filepath.Join(s.dir, "pictures") }

func (s *store) pictures() []string {
	out := []string{}
	files, _ := os.ReadDir(s.pictureDir())
	for _, f := range files {
		if picturePattern.MatchString(f.Name()) {
			out = append(out, f.Name())
		}
	}
	return out
}

func (s *store) addPicture(name string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.pictureDir(), 0o700); err != nil {
		return err
	}
	return writeFile(filepath.Join(s.pictureDir(), name), data)
}

// remove löscht ein Fahrzeug und die Fotos, die danach kein Backup mehr nennt.
func (s *store) remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(filepath.Join(s.dir, id+".csv")); err != nil {
		return err
	}
	left := s.read()
	for _, name := range s.pictures() {
		if !slices.ContainsFunc(left, func(b backup) bool { return strings.Contains(b.CSV, name) }) {
			if err := os.Remove(filepath.Join(s.pictureDir(), name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Das Farbschema liegt beim Programm statt im Browser, weil sich dessen
// Speicher nach der Adresse richtet und die bei jedem Start wechselt.
func (s *store) design() string {
	b, _ := os.ReadFile(filepath.Join(s.dir, "design"))
	if d := string(b); validDesign(d) {
		return d
	}
	return "system"
}

func (s *store) setDesign(d string) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.dir, "design"), []byte(d), 0o600)
}

func validDesign(d string) bool { return d == "light" || d == "dark" || d == "system" }

// presence beendet das Programm, sobald kein Fenster mehr offen ist.
type presence struct {
	mu    sync.Mutex
	n     int
	timer *time.Timer
}

func newPresence(first, grace time.Duration, quit func()) (enter, leave func()) {
	p := &presence{timer: time.AfterFunc(first, quit)}
	return func() { p.mu.Lock(); p.n++; p.timer.Stop(); p.mu.Unlock() },
		func() {
			p.mu.Lock()
			if p.n--; p.n == 0 {
				p.timer.Reset(grace)
			}
			p.mu.Unlock()
		}
}

func pictureType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	}
	return "image/jpeg"
}

func handler(token, host string, s *store, enter, leave func()) http.Handler {
	writeJSON := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	info, _ := debug.ReadBuildInfo()
	index := bytes.Replace(indexHTML, []byte("{{version}}"), []byte(html.EscapeString(versionText(version, info))), 1)
	mux := http.NewServeMux()
	base := "/" + token + "/"
	mux.HandleFunc("GET "+base+"{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src 'self' data:; connect-src 'self'")
		w.Write(bytes.Replace(index, []byte(`data-design="system"`), []byte(`data-design="`+s.design()+`"`), 1))
	})
	mux.HandleFunc("GET "+base+"backups", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, s.list())
	})
	mux.HandleFunc("POST "+base+"backups", func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSize))
		if err != nil {
			writeJSON(w, 413, map[string]string{"error": "Die Datei ist zu groß oder nicht lesbar."})
			return
		}
		ids, err := s.add(data, r.URL.Query().Has("newer"))
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ids": ids})
	})
	mux.HandleFunc("DELETE "+base+"backups/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !idPattern.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		if err := s.remove(id); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET "+base+"pictures", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, s.pictures())
	})
	mux.HandleFunc("GET "+base+"pictures/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		b, err := []byte(nil), os.ErrNotExist
		if picturePattern.MatchString(name) {
			b, err = os.ReadFile(filepath.Join(s.pictureDir(), name))
		}
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", pictureType(name))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(b)
	})
	mux.HandleFunc("PUT "+base+"pictures/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if !picturePattern.MatchString(name) {
			writeJSON(w, 400, map[string]string{"error": "Das ist kein lesbares Foto."})
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSize))
		if err != nil {
			writeJSON(w, 413, map[string]string{"error": "Das Foto ist zu groß oder nicht lesbar."})
			return
		}
		if err := s.addPicture(name, data); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("PUT "+base+"design", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16))
		if err != nil || !validDesign(string(b)) {
			writeJSON(w, 400, map[string]string{"error": "Unbekanntes Farbschema."})
			return
		}
		if err := s.setDesign(string(b)); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET "+base+"alive", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": ok\n\n")
		w.(http.Flusher).Flush()
		enter()
		defer leave()
		<-r.Context().Done()
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "forbidden", 403)
			return
		}
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func main() {
	noOpen := flag.Bool("no-open", false, "kein Fenster öffnen, nur die Adresse ausgeben")
	dir := flag.String("data", "", "Ordner für die gemerkten Backups")
	flag.Parse()
	if *dir == "" {
		cfg, err := os.UserConfigDir()
		if err != nil {
			fail(err)
		}
		*dir = filepath.Join(cfg, "tankbuch")
		// Backups aus der früheren Version „Fuelio-Viewer“ übernehmen.
		if _, err := os.Stat(*dir); os.IsNotExist(err) {
			os.Rename(filepath.Join(cfg, "fuelio-viewer"), *dir)
		}
	}
	s := &store{dir: *dir}
	for _, p := range flag.Args() {
		b, err := os.ReadFile(p)
		if err == nil {
			_, err = s.add(b, false)
		}
		if err != nil {
			fail(fmt.Errorf("%s: %w", p, err))
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fail(err)
	}
	raw := make([]byte, 16)
	rand.Read(raw)
	token := hex.EncodeToString(raw)
	url := fmt.Sprintf("http://%s/%s/", ln.Addr(), token)
	enter, leave := newPresence(2*time.Minute, 8*time.Second, func() { os.Exit(0) })
	fmt.Println(url)
	if !*noOpen {
		if err := openWindow(url); err != nil {
			fmt.Fprintln(os.Stderr, "Bitte die Adresse oben von Hand im Browser öffnen:", err)
		}
	}
	fail(http.Serve(ln, handler(token, ln.Addr().String(), s, enter, leave)))
}
