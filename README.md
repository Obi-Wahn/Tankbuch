# Tankbuch

Zeigt Backups der Android-App Fuelio unter Windows und Linux an (64 Bit, Intel/AMD).

Tankbuch ist ein unabhängiges Projekt. Es ist kein Produkt von Sygic und nicht mit Fuelio oder Sygic verbunden. „Fuelio“ wird hier nur genannt, um das lesbare Dateiformat zu beschreiben.

## Herunterladen

Die fertigen Dateien für Windows und Linux liegen unter [Releases](https://github.com/Obi-Wahn/Tankbuch/releases). GitHub baut sie aus dem Quellcode in diesem Repository.

## Starten

- **Windows:** ZIP entpacken und `Tankbuch.exe` doppelklicken. Das Programm ist nicht signiert, deshalb kann SmartScreen warnen: „Weitere Informationen“, dann „Trotzdem ausführen“.
- **Linux:** `tar xzf Tankbuch-Linux.tar.gz`, dann `./tankbuch`

Danach auf „Backup öffnen“ klicken oder die Datei (ZIP oder CSV) ins Fenster ziehen. Man kann sie auch beim Start angeben: `tankbuch backup.zip`.

„Ordner öffnen“ lädt alle Fahrzeuge auf einmal, zum Beispiel aus dem Sync-Ordner, den Fuelio in Google Drive anlegt. Kommt der Ordner als ZIP von Google, muss er vorher entpackt werden. Tankbuch durchsucht auch Unterordner und nimmt je Fahrzeug den neuesten Stand. Wähle am besten den ganzen Ordner „Fuelio“: Dann erscheinen auch die Fotos aus „Pictures“ in den Details der Tankvorgänge. Tankbuch merkt sich davon eine Kopie, bis das Fahrzeug entfernt wird. Steht ein Foto im Backup erkennbar bei der falschen Tankung, ordnet Tankbuch es nach der Aufnahmezeit zu und weist darauf hin. Der Browser fragt dabei, ob die Dateien „hochgeladen“ werden sollen. Gemeint ist nur die Übergabe an Tankbuch auf demselben Rechner.

## Gut zu wissen

- Das Programm startet einen nur auf diesem Rechner erreichbaren Webserver und öffnet ein Fenster von Edge oder Chrome, sonst den Standardbrowser. Es beendet sich etwa 8 Sekunden, nachdem das Fenster geschlossen wurde.
- Es überträgt keine Daten ins Internet. Nur ein Klick auf einen Kartenlink ruft OpenStreetMap mit den Koordinaten der Tankstelle auf.
- Geöffnete Backups werden als Kopie gemerkt, je Fahrzeug das zuletzt geöffnete („Ordner öffnen“ ersetzt es nur, wenn der Ordner keinen älteren Stand enthält): unter Windows in `%AppData%\tankbuch`, unter Linux in `~/.config/tankbuch`.
- Oben links im Fenster steht, welche Version läuft. Bei selbst gebauten Programmen ohne Versions-Tag steht dort der Git-Commit mit Datum.
- Oben im Fenster lässt sich zwischen hellem und dunklem Farbschema umschalten. „System“ folgt der Einstellung des Betriebssystems. Die Auswahl gilt auch beim nächsten Start.
- Der Durchschnittsverbrauch ist Gesamtmenge durch Gesamtstrecke zwischen Volltankungen, nicht der Mittelwert der Einzelwerte. Er steht in der Einheit, die in Fuelio eingestellt ist, zum Beispiel l/100 km, km/l oder mpg.
- Ab zwei geladenen Fahrzeugen erscheint der Reiter „Vergleich“ mit Kennzahlen und Verläufen nebeneinander. „Gemeinsam“ beschränkt ihn auf die Zeit, aus der es von allen ausgewählten Fahrzeugen Tankungen gibt.
- Beträge werden immer in Euro angezeigt, weil das Backup keine Währung enthält.
- Fahrzeuge mit zwei Tanks (z. B. Benzin und Autogas) werden nicht getrennt ausgewertet.

## Selbst bauen

Go ab 1.22, keine weiteren Abhängigkeiten:

    go test .
    node --test    # Berechnungen im Fenster, braucht Node.js ab 22
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o tankbuch .
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o Tankbuch.exe .

## Neue Version veröffentlichen

Auf GitHub unter „Releases“ ein neues Release mit einem Tag wie `v1.0.0` anlegen. GitHub testet und baut daraufhin beide Versionen und hängt `Tankbuch-Windows.zip` und `Tankbuch-Linux.tar.gz` nach wenigen Minuten an das Release an.
