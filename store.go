package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
)

const dataFileName = "kleingarten-manager-daten.json"

// legacyDataFileName war der Dateiname vor der Umbenennung von
// "Gartenabrechnung". Beim ersten Start nach einem Update wird eine
// vorhandene alte Datendatei automatisch übernommen, damit niemand von Hand
// etwas umbenennen muss.
const legacyDataFileName = "gartenabrechnung-daten.json"

// Store hält den Datenbestand im Speicher und schreibt ihn sicher in eine Datei.
type Store struct {
	mu   sync.Mutex
	dir  string
	path string
	d    *Data

	// Cache für pruefeSicherung, damit nicht bei jedem Seitenaufruf erneut die
	// komplette jüngste Sicherungsdatei gelesen und geparst wird.
	sicherungGeprueft string // Dateiname der zuletzt geprüften Sicherung
	sicherungFehler   string

	// Stand des zweiten Sicherungsordners (nur im Speicher): wann dort zuletzt erfolgreich eine Kopie
	// abgelegt wurde und ob der letzte Versuch scheiterte. zweiteBekannt: einmal aus dem Ordner gelesen.
	zweiteBekannt bool
	zweiteZuletzt time.Time
	zweiteFehler  string
	zweiteVersuch time.Time

	// Mehrplatz-Sperre (siehe sperre.go); leer = keine Sperre (Tests, Kommandozeile)
	sperre         sperrInfo
	sperrToken     string
	sperrPort      int // Port dieses Programms, wird in die Sperre geschrieben
	sperreVerloren string

	// gespeichert: der zuletzt erfolgreich geschriebene Stand. Scheitert das Speichern (Platte voll, Stick
	// abgezogen, Sperre verloren), kehrt der Speicher dorthin zurück – sonst zeigte das Programm Änderungen,
	// die nicht in der Datei stehen und beim nächsten Start fehlen.
	gespeichert []byte
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func openStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// Schreibrechte prüfen
	probe := filepath.Join(dir, ".schreibtest")
	if err := os.WriteFile(probe, []byte("x"), 0o600); err != nil {
		return nil, fmt.Errorf("Ordner %s ist nicht beschreibbar: %w", dir, err)
	}
	_ = os.Remove(probe)

	s := &Store{dir: dir, path: filepath.Join(dir, dataFileName)}
	setzeLogoQuelle(dir)
	s.leereDruckOrdner() // übrig gebliebene Druckdateien mit Namen und Anschriften aus einem früheren Start
	// Umstieg von der alten Datendatei (vor der Umbenennung): einmalig übernehmen,
	// falls noch keine neue Datei existiert.
	if _, err := os.Stat(s.path); errors.Is(err, os.ErrNotExist) {
		legacy := filepath.Join(dir, legacyDataFileName)
		if _, lerr := os.Stat(legacy); lerr == nil {
			_ = os.Rename(legacy, s.path)
		}
	}
	raw, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		s.d = newData()
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		d, err := parseDaten(raw)
		switch {
		case errors.Is(err, errNeuereVersion):
			return nil, fmt.Errorf("Die Datendatei %s stammt aus einer neueren Programmversion. Bitte den %s auf die neueste Version aktualisieren, sonst gehen Angaben verloren", s.path, appName)
		case err != nil:
			return nil, fmt.Errorf("Datendatei %s ist beschädigt (%v). Bitte eine Sicherung aus dem Ordner »Sicherungen« zurückkopieren oder im Programm unter Admin → Import / Export / Sicherung wiederherstellen", s.path, err)
		}
		s.d = d
		s.gespeichert = raw
		s.ensureYear(d.Settings.Jahr)
		if s.migriereBelege() {
			if err := s.saveLocked(); err != nil {
				return nil, err
			}
		}
	}
	return s, nil
}

var errNeuereVersion = errors.New("Datenversion zu neu")

// parseDaten liest eine Datendatei oder Sicherung und stellt sicher, dass die Pflichtfelder vorhanden sind.
// Dateien einer neueren Datenversion werden abgelehnt, weil beim Zurückschreiben unbekannte Felder
// verloren gingen.
func parseDaten(raw []byte) (*Data, error) {
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	if d.Version > datenVersion {
		return nil, errNeuereVersion
	}
	if d.Jahre == nil {
		d.Jahre = map[string]*Jahr{}
	}
	if d.Paechter == nil {
		d.Paechter = []Paechter{}
	}
	if d.Rechnungen == nil {
		d.Rechnungen = []*Rechnung{}
	}
	texteBereinigen(reflect.ValueOf(&d))
	return &d, nil
}

// migriereBelege überführt das alte einzelne Beleg-Feld (vor Mehrfach-Belegen)
// in die neue Belege-Liste. Läuft nur beim Öffnen, bevor andere Anfragen
// möglich sind, daher ohne zusätzliche Sperre. Meldet zurück, ob sich etwas
// geändert hat.
func (s *Store) migriereBelege() bool {
	changed := false
	for _, j := range s.d.Jahre {
		for i := range j.Ausgaben {
			if j.Ausgaben[i].Beleg != "" {
				j.Ausgaben[i].Belege = append(j.Ausgaben[i].Belege, j.Ausgaben[i].Beleg)
				j.Ausgaben[i].Beleg = ""
				changed = true
			}
		}
	}
	return changed
}

func (s *Store) ensureYear(y int) *Jahr {
	k := yearKey(y)
	j := s.d.Jahre[k]
	if j == nil {
		j = &Jahr{}
		s.d.Jahre[k] = j
	}
	if j.Ablesungen == nil {
		j.Ablesungen = map[string]Ablesung{}
	}
	return j
}

// saveLocked schreibt atomar (erst temporäre Datei, dann umbenennen) und legt
// höchstens eine Tagessicherung an. Scheitert es, kehrt der Speicher zum zuletzt gespeicherten Stand zurück:
// Was das Programm zeigt, steht dann auch in der Datei. Der Aufrufer hält s.mu und darf nach einem Fehler
// keine vorher geholten Zeiger in s.d mehr verwenden.
func (s *Store) saveLocked() error {
	if err := s.schreibeLocked(); err != nil {
		s.zuruecksetzenLocked()
		return err
	}
	return nil
}

func (s *Store) schreibeLocked() error {
	if err := s.sperrePruefenLocked(); err != nil {
		return err
	}
	s.anfangNachfuehrenLocked()
	texteBereinigen(reflect.ValueOf(s.d))
	raw, err := json.MarshalIndent(s.d, "", "  ")
	if err != nil {
		return err
	}
	s.dailyBackup()
	if err := schreibeAtomar(s.path, raw, 0o600); err != nil {
		return err
	}
	s.gespeichert = raw
	return nil
}

// zuruecksetzenLocked stellt den zuletzt gespeicherten Stand wieder her (siehe gespeichert). Der Aufrufer hält s.mu.
func (s *Store) zuruecksetzenLocked() {
	if s.gespeichert == nil {
		return
	}
	d, err := parseDaten(s.gespeichert)
	if err != nil {
		return
	}
	s.d = d
	s.ensureYear(d.Settings.Jahr)
	s.migriereBelege()
}

// schreibeAtomar schreibt eine Datei so, dass nach einem Absturz oder Stromausfall entweder der alte
// oder der neue Inhalt vorliegt, nie eine halb geschriebene oder leere Datei: erst in eine temporäre
// Datei schreiben, auf den Datenträger zwingen (fsync), dann umbenennen.
func schreibeAtomar(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(tmp)
		return werr
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// auch den Ordnereintrag sichern (unter Windows nicht möglich, dort ohne Wirkung)
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

func (s *Store) backupDir() string { return filepath.Join(s.dir, "Sicherungen") }

// maxAuditLog: so viele Einträge behält das Änderungsprotokoll. Da Zahlungen und Ausgaben einzeln erscheinen,
// reicht das bei 100 Gärten für mehrere Jahre, also über mindestens eine Kassenprüfung hinaus.
const maxAuditLog = 5000

// audit hängt einen Eintrag ans Änderungsprotokoll an (höchstens maxAuditLog behalten).
// Der Aufrufer hält s.mu; speichert nicht selbst, das übernimmt der anschließende saveLocked.
func (s *Store) audit(format string, args ...any) {
	s.d.AuditLog = append(s.d.AuditLog, AuditEntry{Zeit: time.Now().Format(time.RFC3339), Aktion: fmt.Sprintf(format, args...)})
	if n := len(s.d.AuditLog); n > maxAuditLog {
		s.d.AuditLog = append([]AuditEntry(nil), s.d.AuditLog[n-maxAuditLog:]...)
	}
}

// mirrorToSecondary kopiert eine Sicherungsdatei zusätzlich in den (optionalen,
// vom Vorstand frei gewählten) zweiten Sicherungsordner, z. B. einen USB-Stick
// oder ein Netzlaufwerk, und räumt dort nach denselben Regeln auf wie im
// eigenen Sicherungsordner. Fehler (Ordner nicht erreichbar, USB-Stick nicht
// eingesteckt, ...) halten das Programm nicht auf; sie werden gemerkt und in
// der Übersicht als Erinnerung angezeigt.
func (s *Store) mirrorToSecondary(name string, data []byte) {
	dir := strings.TrimSpace(s.d.Settings.ZweiteSicherung)
	if dir == "" {
		return
	}
	s.zweiteVersuch = time.Now()
	err := os.MkdirAll(dir, 0o700)
	if err == nil {
		err = schreibeAtomar(filepath.Join(dir, name), data, 0o600)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Sicherung konnte nicht in den zweiten Ordner geschrieben werden:", err)
		s.zweiteFehler = "Der zweite Sicherungsordner war bei der letzten Sicherung nicht erreichbar"
		return
	}
	s.zweiteFehler, s.zweiteZuletzt, s.zweiteBekannt = "", time.Now(), true
	raeumeSicherungenAuf(dir)
}

// zweiteSicherungStand beschreibt den zweiten Sicherungsordner für die Erinnerung in der Übersicht.
type zweiteSicherungStand struct {
	Eingerichtet bool   `json:"eingerichtet"`
	Zuletzt      string `json:"zuletzt,omitempty"` // JJJJ-MM-TT der jüngsten Kopie dort
	Fehler       string `json:"fehler,omitempty"`
}

// zweiteSicherungLocked liefert den Stand des zweiten Sicherungsordners. Beim ersten Aufruf nach dem
// Programmstart (oder nach dem Ändern des Ordners) wird die jüngste vorhandene Kopie im Ordner gesucht.
func (s *Store) zweiteSicherungLocked() zweiteSicherungStand {
	dir := strings.TrimSpace(s.d.Settings.ZweiteSicherung)
	if dir == "" {
		return zweiteSicherungStand{}
	}
	if !s.zweiteBekannt {
		s.zweiteBekannt = true
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				n := e.Name()
				if !strings.HasSuffix(n, ".json") || !(strings.HasPrefix(n, backupPrefix) || strings.HasPrefix(n, legacyBackupPrefix)) {
					continue
				}
				if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() && fi.ModTime().After(s.zweiteZuletzt) {
					s.zweiteZuletzt = fi.ModTime()
				}
			}
		}
	}
	z := zweiteSicherungStand{Eingerichtet: true, Fehler: s.zweiteFehler}
	if !s.zweiteZuletzt.IsZero() {
		z.Zuletzt = s.zweiteZuletzt.Format("2006-01-02")
	}
	return z
}

// zweiteSicherungGeaendert setzt den gemerkten Stand zurück, wenn ein anderer Ordner eingetragen wurde.
func (s *Store) zweiteSicherungGeaendert() {
	s.zweiteBekannt, s.zweiteZuletzt, s.zweiteFehler, s.zweiteVersuch = false, time.Time{}, "", time.Time{}
}

// ---------------------------------------------------------------- Gartenverlauf
//
// Die Belegungshistorie wird unabhängig vom Abrechnungsjahr anhand des echten
// Kalenderdatums geführt. Der Aufrufer hält jeweils s.mu.

// gartenOeffnen trägt einen neuen, noch offenen Abschnitt ein (Bis bleibt leer).
func (s *Store) gartenOeffnen(id, gartennr, mitgliedsnr, name string) {
	s.gartenOeffnenAb(id, gartennr, mitgliedsnr, name, time.Now().Format("2006-01-02"))
}

// gartenVergeben eröffnet einen Abschnitt ab einem bestimmten Tag für eine echte Vergabe (Pächterwechsel
// oder freier Garten von der Warteliste).
func (s *Store) gartenVergeben(id, gartennr, mitgliedsnr, name, seit string) {
	s.gartenOeffnenAb(id, gartennr, mitgliedsnr, name, seit)
	if n := len(s.d.GartenHistorie); n > 0 && s.d.GartenHistorie[n-1].PaechterID == id {
		s.d.GartenHistorie[n-1].Vergeben = true
	}
}

// gartenOeffnenAb eröffnet einen Abschnitt ab einem bestimmten Tag.
func (s *Store) gartenOeffnenAb(id, gartennr, mitgliedsnr, name, seit string) {
	gartennr = strings.TrimSpace(gartennr)
	if gartennr == "" {
		return
	}
	s.d.GartenHistorie = append(s.d.GartenHistorie, GartenEintrag{
		Gartennr: gartennr, PaechterID: id, Mitgliedsnr: mitgliedsnr, Name: name, Seit: seit,
	})
}

// gartenSchliessen beendet den offenen Abschnitt eines Pächters (z. B. bei
// Gartenwechsel oder Löschung).
func (s *Store) gartenSchliessen(id, bis string) {
	for i := range s.d.GartenHistorie {
		e := &s.d.GartenHistorie[i]
		if e.PaechterID == id && e.Bis == "" {
			e.Bis = bis
			if bis < e.Seit {
				// Übergabe lag vor dem Tag, an dem der Pächter ins Programm eingetragen wurde: kein Zeitraum mit Ende vor Beginn
				e.Seit = bis
			}
		}
	}
}

// gartenWiederOeffnen macht eine Schließung rückgängig (Papierkorb wiederhergestellt). Nur der jüngste Abschnitt:
// Hat der Pächter am selben Tag vorher den Garten gewechselt, bleibt der alte Abschnitt beendet.
func (s *Store) gartenWiederOeffnen(id, bis string) {
	for i := len(s.d.GartenHistorie) - 1; i >= 0; i-- {
		e := &s.d.GartenHistorie[i]
		if e.PaechterID == id && e.Bis == bis {
			e.Bis = ""
			return
		}
	}
}

// gartenAktualisieren hält Name/Mitgliedsnr im offenen Abschnitt aktuell, wenn
// sich diese ändern, ohne dass der Garten selbst wechselt.
func (s *Store) gartenAktualisieren(id, mitgliedsnr, name string) {
	for i := range s.d.GartenHistorie {
		e := &s.d.GartenHistorie[i]
		if e.PaechterID == id && e.Bis == "" {
			e.Mitgliedsnr, e.Name = mitgliedsnr, name
		}
	}
}

// gartenWechsel behandelt einen Garten- oder Stammdatenwechsel beim Speichern
// eines Pächters: schließt den alten Abschnitt bei Gartenwechsel und eröffnet
// bei Bedarf einen neuen, sonst werden nur Name/Mitgliedsnr nachgezogen.
func (s *Store) gartenWechsel(id, altGartennr, neuGartennr, mitgliedsnr, name string) {
	altGartennr, neuGartennr = strings.TrimSpace(altGartennr), strings.TrimSpace(neuGartennr)
	if altGartennr == neuGartennr {
		s.gartenAktualisieren(id, mitgliedsnr, name)
		return
	}
	if altGartennr != "" {
		s.gartenSchliessen(id, time.Now().Format("2006-01-02"))
	}
	s.gartenOeffnen(id, neuGartennr, mitgliedsnr, name)
}

// sicherungsOrdnerPruefen bereinigt den vom Admin eingetragenen zweiten Sicherungsordner: nur ein vollständiger
// Pfad (z. B. E:\Sicherung oder \\server\freigabe), ohne Steuerzeichen; ein relativer Pfad hinge davon ab,
// aus welchem Ordner das Programm gestartet wurde.
func sicherungsOrdnerPruefen(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", nil
	}
	for _, r := range dir {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("Der Ordnername enthält unzulässige Zeichen")
		}
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("Bitte den vollständigen Pfad des Ordners eintragen, z. B. E:\\Kleingarten-Sicherung")
	}
	return filepath.Clean(dir), nil
}

// checkWritableDir prüft, ob in einen Ordner geschrieben werden kann (legt ihn
// bei Bedarf an). Für die Validierung eines vom Benutzer eingetragenen Pfades,
// z. B. des zweiten Sicherungsordners, damit Tippfehler sofort auffallen.
// Die Probedatei wird exklusiv neu angelegt, damit nie eine vorhandene Datei oder Verknüpfung
// gleichen Namens überschrieben wird.
func checkWritableDir(dir string) error {
	dir, err := sicherungsOrdnerPruefen(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("Ordner %s kann nicht angelegt werden: %w", dir, err)
	}
	probe := filepath.Join(dir, fmt.Sprintf(".schreibtest-%d", time.Now().UnixNano()))
	f, err := os.OpenFile(probe, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("Ordner %s ist nicht beschreibbar: %w", dir, err)
	}
	_ = f.Close()
	_ = os.Remove(probe)
	return nil
}

// letzteSicherung liefert den Zeitpunkt der jüngsten Sicherungsdatei (leer,
// wenn noch keine existiert). Für die Übersicht auf der Startseite.
func (s *Store) letzteSicherung() time.Time {
	t, _ := s.letzteSicherungMitName()
	return t
}

func (s *Store) letzteSicherungMitName() (time.Time, string) {
	entries, err := os.ReadDir(s.backupDir())
	if err != nil {
		return time.Time{}, ""
	}
	var newest time.Time
	var name string
	for _, e := range entries {
		// fremde Dateien (.DS_Store vom Mac, von Hand Hineinkopiertes) sind keine Sicherungen
		if !istSicherung(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.ModTime().After(newest) {
			newest, name = info.ModTime(), e.Name()
		}
	}
	return newest, name
}

// pruefeSicherung liest die jüngste Sicherungsdatei probeweise ein und meldet
// einen kurzen Hinweistext zurück, falls sie beschädigt ist (z. B. durch einen
// Festplattenfehler oder einen abgebrochenen Schreibvorgang). Leer = alles gut
// oder noch keine Sicherung vorhanden.
func (s *Store) pruefeSicherung() string {
	_, name := s.letzteSicherungMitName()
	if name == "" {
		return ""
	}
	if name == s.sicherungGeprueft {
		return s.sicherungFehler // schon geprüft, nicht erneut von der Platte lesen
	}
	fehler := ""
	raw, err := os.ReadFile(filepath.Join(s.backupDir(), name))
	if err != nil {
		fehler = "Die jüngste Sicherung (" + name + ") konnte nicht gelesen werden"
	} else {
		var d Data
		if err := json.Unmarshal(raw, &d); err != nil {
			fehler = "Die jüngste Sicherung (" + name + ") ist beschädigt und sollte geprüft werden"
		}
	}
	s.sicherungGeprueft, s.sicherungFehler = name, fehler
	return fehler
}

func (s *Store) dailyBackup() {
	old, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	dir := s.backupDir()
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	base := backupPrefix + time.Now().Format("2006-01-02") + ".json"
	name := filepath.Join(dir, base)
	if _, err := os.Stat(name); err == nil {
		// heute schon gesichert; war der zweite Ordner dabei nicht erreichbar (USB-Stick nicht
		// eingesteckt), höchstens alle paar Minuten einen neuen Versuch machen
		if s.zweiteFehler != "" && time.Since(s.zweiteVersuch) > 5*time.Minute {
			if heute, err := os.ReadFile(name); err == nil {
				s.mirrorToSecondary(base, heute)
			}
		}
		return
	}
	// ganz oder gar nicht: eine halbe Sicherung (Platte voll) gälte den Tag über als erledigt; ältere Sicherungen
	// werden nur weggeräumt, wenn die neue wirklich da ist
	if err := schreibeAtomar(name, old, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "Tagessicherung konnte nicht geschrieben werden:", err)
	} else {
		raeumeSicherungenAuf(dir)
	}
	s.mirrorToSecondary(base, old)
}

// Aufbewahrung der Sicherungen: die letzten 60 Tagessicherungen, die letzten 60 Sicherungen zu
// Ereignissen (Löschen, Import, ...) und davon getrennt die Sicherungen vor dem Jahreswechsel, damit
// sich der Stand jedes Abrechnungsjahres über die ganze Aufbewahrungsfrist zurückholen lässt.
const (
	behalteTagessicherungen  = 60
	behalteEreignissicherung = 60
	behalteJahressicherungen = aufbewahrungJahre + 2
	jahreswechselAnlass      = "vor-Jahreswechsel"
)

func istSicherung(n string) bool {
	return (strings.HasPrefix(n, backupPrefix) || strings.HasPrefix(n, legacyBackupPrefix)) && strings.HasSuffix(n, ".json")
}

func isJahresSicherung(n string) bool {
	return istSicherung(n) && strings.HasSuffix(n, "-"+jahreswechselAnlass+".json")
}

// raeumeSicherungenAuf löscht in einem Sicherungsordner die überzähligen alten Sicherungen.
func raeumeSicherungenAuf(dir string) {
	pruneBackups(dir, isDailyBackup, behalteTagessicherungen)
	pruneBackups(dir, func(n string) bool { return istSicherung(n) && !isDailyBackup(n) && !isJahresSicherung(n) }, behalteEreignissicherung)
	pruneBackups(dir, isJahresSicherung, behalteJahressicherungen)
}

// backupPrefix ist der aktuelle Dateiname-Präfix für Sicherungen.
// legacyBackupPrefix (vor der Umbenennung) wird beim Aufräumen weiterhin
// erkannt, damit alte Sicherungen nicht als Datenmüll liegen bleiben, der
// nie mitgezählt oder aufgeräumt wird.
const (
	backupPrefix       = "kleingarten-manager-daten-"
	legacyBackupPrefix = "gartenabrechnung-daten-"
)

// isDailyBackup erkennt Tagessicherungen (…-daten-JJJJ-MM-TT.json).
func isDailyBackup(name string) bool {
	d, ok := strings.CutPrefix(name, backupPrefix)
	if !ok {
		d, ok = strings.CutPrefix(name, legacyBackupPrefix)
		if !ok {
			return false
		}
	}
	d, ok = strings.CutSuffix(d, ".json")
	if !ok {
		return false
	}
	_, err := parseDate(d)
	return err == nil
}

// pruneBackups behält von den Sicherungen, auf die match passt, nur die neuesten keep.
// Tages- und Ereignissicherungen werden getrennt gezählt, damit viele Ereignisse
// keine Tagessicherungen verdrängen.
func pruneBackups(dir string, match func(string) bool, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if match(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > keep {
		_ = os.Remove(filepath.Join(dir, names[0]))
		names = names[1:]
	}
}

// snapshotBackup legt eine benannte Sicherung an (z. B. vor dem Jahreswechsel).
func (s *Store) snapshotBackup(label string) {
	old, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	dir := s.backupDir()
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	name := fmt.Sprintf("%s%s-%s.json", backupPrefix, time.Now().Format("2006-01-02_150405"), label)
	if err := schreibeAtomar(filepath.Join(dir, name), old, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "Sicherung konnte nicht geschrieben werden:", err)
	} else {
		raeumeSicherungenAuf(dir)
	}
	s.mirrorToSecondary(name, old)
}

// yearView liefert Einstellungen, Pächter und Ablesungen für ein Jahr.
// Für abgeschlossene Jahre kommen die eingefrorenen Kopien zurück.
type yearView struct {
	Jahr       int
	Settings   Settings
	Paechter   []Paechter
	Ablesungen map[string]Ablesung
	ReadOnly   bool
}

func (s *Store) viewLocked(year int) (yearView, bool) {
	j := s.d.Jahre[yearKey(year)]
	if j == nil {
		return yearView{}, false
	}
	v := yearView{Jahr: year, Ablesungen: j.Ablesungen}
	if j.Abgeschlossen && j.Settings != nil {
		v.Settings = *j.Settings
		// Wer schon vor dem Jahreswechsel im Papierkorb lag, steht mit in der Kopie, zählte aber im laufenden Jahr
		// nicht mit – und darf auch danach nicht wieder in den Berichten auftauchen.
		v.Paechter = aktivePaechter(j.Paechter)
		v.ReadOnly = true
	} else {
		v.Settings = s.d.Settings
		v.Paechter = aktivePaechter(s.d.Paechter)
	}
	return v, true
}

// aktivePaechter blendet Pächter im Papierkorb aus. In abgeschlossenen Jahren zählt der Stand beim Jahreswechsel
// (eingefrorene Kopie), egal ob der Pächter seither gelöscht wurde.
func aktivePaechter(all []Paechter) []Paechter {
	out := make([]Paechter, 0, len(all))
	for _, p := range all {
		if !p.Geloescht {
			out = append(out, p)
		}
	}
	return out
}

func (s *Store) years() []int {
	var ys []int
	for k := range s.d.Jahre {
		var y int
		if _, err := fmt.Sscanf(k, "%d", &y); err == nil {
			ys = append(ys, y)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(ys)))
	return ys
}
