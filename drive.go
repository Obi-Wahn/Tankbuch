package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Der Import nutzt die Dateiauswahl von Google im Browser. Mit der Berechtigung
// drive.file sieht Tankbuch nur die dort ausgewählten Dateien. Das Zugriffstoken
// wird nur für diesen einen Import benutzt und nicht gespeichert.
const (
	driveScope = "https://www.googleapis.com/auth/drive.file"
)

type driveClient struct {
	ID     string `json:"client_id"`
	Secret string `json:"client_secret"`
}

type driveResult struct {
	IDs   []string `json:"ids"`
	Error string   `json:"error"`
}

type drive struct {
	store                      store
	authURL, tokenURL, fileURL string
	http                       *http.Client

	mu              sync.Mutex
	state, verifier string // laufende Anmeldung, nur einmal gültig
	windows         map[chan driveResult]bool
}

func newDrive(s store) *drive {
	return &drive{
		store:    s,
		authURL:  "https://accounts.google.com/o/oauth2/v2/auth",
		tokenURL: "https://oauth2.googleapis.com/token",
		fileURL:  "https://www.googleapis.com/drive/v3/files/",
		http:     &http.Client{Timeout: 2 * time.Minute},
		windows:  map[chan driveResult]bool{},
	}
}

func (d *drive) clientPath() string { return filepath.Join(d.store.dir, "google-client.json") }

// parseClient liest die Zugangsdatei, die Google für eine Desktop-App ausgibt.
func parseClient(data []byte) (c driveClient, err error) {
	var f struct{ Installed, Web *driveClient }
	if json.Unmarshal(data, &f) != nil {
		return c, errors.New("Das ist keine Zugangsdatei von Google (JSON).")
	}
	if f.Installed == nil {
		if f.Web != nil {
			return c, errors.New("Diese Zugangsdatei gehört zu einer Webanwendung. Lege bei Google einen Client vom Typ „Desktop-App“ an.")
		}
		return c, errors.New("Das ist keine Zugangsdatei für eine Desktop-App.")
	}
	if f.Installed.ID == "" || f.Installed.Secret == "" {
		return c, errors.New("In der Zugangsdatei fehlen Client-ID oder Clientschlüssel.")
	}
	return *f.Installed, nil
}

func (d *drive) client() (driveClient, error) {
	b, err := os.ReadFile(d.clientPath())
	if os.IsNotExist(err) {
		return driveClient{}, errors.New("Google Drive ist noch nicht eingerichtet.")
	}
	if err != nil {
		return driveClient{}, err
	}
	return parseClient(b)
}

func (d *drive) saveClient(data []byte) error {
	if _, err := parseClient(data); err != nil {
		return err
	}
	if err := os.MkdirAll(d.store.dir, 0o700); err != nil {
		return err
	}
	p := d.clientPath()
	if err := os.WriteFile(p+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

func (d *drive) removeClient() error {
	if err := os.Remove(d.clientPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func randomHex() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// begin startet eine Anmeldung und liefert die Adresse der Dateiauswahl.
func (d *drive) begin(redirect string) (string, error) {
	c, err := d.client()
	if err != nil {
		return "", err
	}
	state, verifier := randomHex(), randomHex()
	d.mu.Lock()
	d.state, d.verifier = state, verifier
	d.mu.Unlock()
	sum := sha256.Sum256([]byte(verifier))
	return d.authURL + "?" + url.Values{
		"client_id":             {c.ID},
		"redirect_uri":          {redirect},
		"response_type":         {"code"},
		"scope":                 {driveScope},
		"state":                 {state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
		"prompt":                {"consent"},
		"trigger_onepick":       {"true"},
		"allow_multiple":        {"true"},
	}.Encode(), nil
}

// take gibt den Prüfwert der laufenden Anmeldung zurück und macht sie ungültig.
func (d *drive) take(state string) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if state == "" || state != d.state {
		return "", false
	}
	v := d.verifier
	d.state, d.verifier = "", ""
	return v, true
}

// finish verarbeitet die Rückkehr von Google und importiert die gewählten Dateien.
func (d *drive) finish(ctx context.Context, q url.Values, verifier, redirect string) (res driveResult) {
	res.IDs = []string{}
	switch e := q.Get("error"); e {
	case "":
	case "access_denied":
		res.Error = "Der Import aus Google Drive wurde abgebrochen."
		return
	default:
		res.Error = "Google meldet einen Fehler: " + e
		return
	}
	var files []string
	for _, id := range strings.Split(q.Get("picked_file_ids"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			files = append(files, id)
		}
	}
	if len(files) == 0 {
		res.Error = "In Google Drive wurde keine Datei ausgewählt."
		return
	}
	token, err := d.token(ctx, q.Get("code"), verifier, redirect)
	if err != nil {
		res.Error = err.Error()
		return
	}
	var errs []string
	for i, id := range files {
		data, err := d.download(ctx, token, id)
		if err == nil {
			var ids []string
			if ids, err = d.store.add(data); err == nil {
				res.IDs = append(res.IDs, ids...)
				continue
			}
		}
		if len(files) > 1 {
			err = fmt.Errorf("Datei %d von %d: %w", i+1, len(files), err)
		}
		errs = append(errs, err.Error())
	}
	res.Error = strings.Join(errs, " ")
	return
}

func (d *drive) token(ctx context.Context, code, verifier, redirect string) (string, error) {
	c, err := d.client()
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", d.tokenURL, strings.NewReader(url.Values{
		"client_id":     {c.ID},
		"client_secret": {c.Secret},
		"code":          {code},
		"code_verifier": {verifier},
		"grant_type":    {"authorization_code"},
		"redirect_uri":  {redirect},
	}.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	b, err := d.do(req)
	if err != nil {
		return "", err
	}
	var t struct {
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(b, &t) != nil || t.AccessToken == "" {
		return "", errors.New("Google hat keinen Zugriff erteilt.")
	}
	return t.AccessToken, nil
}

func (d *drive) download(ctx context.Context, token, id string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", d.fileURL+url.PathEscape(id)+"?alt=media&supportsAllDrives=true", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return d.do(req)
}

func (d *drive) do(req *http.Request) ([]byte, error) {
	resp, err := d.http.Do(req)
	if err != nil {
		return nil, errors.New("Google ist nicht erreichbar. Prüfe die Internetverbindung.")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil {
		return nil, errors.New("Die Verbindung zu Google wurde unterbrochen.")
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Google meldet einen Fehler (%d): %s", resp.StatusCode, googleError(b))
	}
	if len(b) > maxSize {
		return nil, errors.New("Die Datei ist zu groß.")
	}
	return b, nil
}

// googleError liest die Meldung aus den beiden Fehlerformaten von Google.
func googleError(b []byte) string {
	var api struct {
		Error struct{ Message string }
	}
	if json.Unmarshal(b, &api) == nil && api.Error.Message != "" {
		return api.Error.Message
	}
	var auth struct {
		Error       string
		Description string `json:"error_description"`
	}
	if json.Unmarshal(b, &auth) == nil && auth.Error != "" {
		return strings.TrimSpace(auth.Error + " " + auth.Description)
	}
	return "keine nähere Angabe"
}

// subscribe meldet ein Fenster an, das Import-Ergebnisse erhalten soll.
func (d *drive) subscribe() (<-chan driveResult, func()) {
	c := make(chan driveResult, 4)
	d.mu.Lock()
	d.windows[c] = true
	d.mu.Unlock()
	return c, func() { d.mu.Lock(); delete(d.windows, c); d.mu.Unlock() }
}

func (d *drive) publish(r driveResult) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for c := range d.windows {
		select {
		case c <- r:
		default:
		}
	}
}

// routes ergänzt die Adressen für den Import. Die Rückkehradresse enthält das
// Token des Programms nicht, weil sie an Google geht; sie ist über state geschützt.
// Google beschreibt für Desktop-Apps nur die Form http://127.0.0.1:Port ohne Pfad.
func (d *drive) routes(mux *http.ServeMux, base, host string) {
	redirect := "http://" + host
	mux.HandleFunc("GET "+base+"drive/client", func(w http.ResponseWriter, r *http.Request) {
		_, err := d.client()
		writeJSON(w, 200, map[string]bool{"ready": err == nil})
	})
	mux.HandleFunc("POST "+base+"drive/client", func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			err = errors.New("Das ist keine Zugangsdatei von Google.")
		} else {
			err = d.saveClient(data)
		}
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]bool{"ready": true})
	})
	mux.HandleFunc("DELETE "+base+"drive/client", func(w http.ResponseWriter, r *http.Request) {
		if err := d.removeClient(); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]bool{"ready": false})
	})
	mux.HandleFunc("GET "+base+"drive/start", func(w http.ResponseWriter, r *http.Request) {
		to, err := d.begin(redirect)
		if err != nil {
			drivePage(w, 400, err.Error())
			return
		}
		http.Redirect(w, r, to, http.StatusFound)
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		verifier, ok := d.take(q.Get("state"))
		if !ok {
			drivePage(w, 400, "Diese Anmeldung ist nicht mehr gültig. Starte den Import in Tankbuch neu.")
			return
		}
		res := d.finish(r.Context(), q, verifier, redirect)
		d.publish(res)
		switch {
		case res.Error == "":
			drivePage(w, 200, "Der Import ist fertig. Du kannst diesen Tab schließen und zu Tankbuch zurückkehren.")
		case len(res.IDs) > 0:
			drivePage(w, 200, "Der Import ist nur teilweise gelungen. "+res.Error)
		default:
			drivePage(w, 400, res.Error)
		}
	})
}

func drivePage(w http.ResponseWriter, code int, text string) {
	var b bytes.Buffer
	fmt.Fprintf(&b, `<!DOCTYPE html><html lang="de"><meta charset="utf-8"><title>Tankbuch</title><style>:root{color-scheme:light dark}body{font:16px/1.5 system-ui,sans-serif;max-width:520px;margin:15vh auto;padding:0 20px;text-align:center}</style><h1>Tankbuch</h1><p>%s</p></html>`, html.EscapeString(text))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(code)
	w.Write(b.Bytes())
}
