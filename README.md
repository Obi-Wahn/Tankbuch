# Tankbuch

Zeigt Backups der Android-App Fuelio unter Windows und Linux an (64 Bit, Intel/AMD).

Tankbuch ist ein unabhängiges Projekt. Es ist kein Produkt von Sygic und nicht mit Fuelio oder Sygic verbunden. „Fuelio“ wird hier nur genannt, um das lesbare Dateiformat zu beschreiben.

## Herunterladen

Die fertigen Dateien für Windows und Linux liegen unter [Releases](https://github.com/Obi-Wahn/Tankbuch/releases). GitHub baut sie aus dem Quellcode in diesem Repository.

## Starten

- **Windows:** ZIP entpacken und `Tankbuch.exe` doppelklicken. Das Programm ist nicht signiert, deshalb kann SmartScreen warnen: „Weitere Informationen“, dann „Trotzdem ausführen“.
- **Linux:** `tar xzf Tankbuch-Linux.tar.gz`, dann `./tankbuch`

Danach auf „Backup öffnen“ klicken oder die Datei (ZIP oder CSV) ins Fenster ziehen. Man kann sie auch beim Start angeben: `tankbuch backup.zip`.

## Aus Google Drive importieren

Über „Aus Google Drive“ lassen sich Backups direkt öffnen, die Fuelio in Google Drive unter `Android/Fuelio/backup-csv` abgelegt hat. Dafür ist einmalig ein eigener, kostenloser Zugang bei Google nötig. Tankbuch zeigt die Schritte beim ersten Klick an.

- Die Dateien wählt man auf einer Seite von Google aus. Tankbuch kann nur diese Dateien lesen (Berechtigung `drive.file`).
- Die Anmeldung gilt nur für diesen einen Import und wird nicht gespeichert.
- Die Zugangsdatei von Google liegt als `google-client.json` neben den gemerkten Backups. Sie gehört nicht ins Repository.

## Gut zu wissen

- Das Programm startet einen nur auf diesem Rechner erreichbaren Webserver und öffnet ein Fenster von Edge oder Chrome, sonst den Standardbrowser. Es beendet sich etwa 8 Sekunden, nachdem das Fenster geschlossen wurde.
- Es überträgt keine Tankdaten ins Internet. Mit Google verbindet es sich nur beim Import aus Google Drive und lädt dabei die ausgewählten Dateien herunter. Ein Klick auf einen Kartenlink ruft OpenStreetMap mit den Koordinaten der Tankstelle auf.
- Geöffnete Backups werden als Kopie gemerkt, je Fahrzeug das zuletzt geöffnete: unter Windows in `%AppData%\tankbuch`, unter Linux in `~/.config/tankbuch`.
- Der Durchschnittsverbrauch ist Gesamtmenge durch Gesamtstrecke zwischen Volltankungen, nicht der Mittelwert der Einzelwerte.
- Beträge werden immer in Euro angezeigt, weil das Backup keine Währung enthält.
- Fahrzeuge mit zwei Tanks (z. B. Benzin und Autogas) werden nicht getrennt ausgewertet.

## Selbst bauen

Go ab 1.22, keine weiteren Abhängigkeiten:

    go test .
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o tankbuch .
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o Tankbuch.exe .

## Neue Version veröffentlichen

Auf GitHub unter „Releases“ ein neues Release mit einem Tag wie `v1.0.0` anlegen. GitHub testet und baut daraufhin beide Versionen und hängt `Tankbuch-Windows.zip` und `Tankbuch-Linux.tar.gz` nach wenigen Minuten an das Release an.
