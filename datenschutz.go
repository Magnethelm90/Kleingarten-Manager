package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// aufbewahrungJahre ist die Frist, nach der Rechnungen und die daraus entstandenen
// Jahresunterlagen ihren Personenbezug verlieren. Bewusst die längere der gängigen
// Fristen (Bücher und Jahresabschlüsse 10 Jahre, reine Buchungsbelege seit 2025
// meist 8 Jahre). Die Frist beginnt mit dem Ende des Kalenderjahres der Ausstellung.
// Ob eine kürzere Frist gilt, klärt der Verein mit Steuerberatung oder Kassenprüfern.
const aufbewahrungJahre = 10

// datenVersion ist die Version des Dateiformats, das dieses Programm lesen und schreiben kann.
const datenVersion = 1

const (
	geloeschtText       = "(gelöscht)"
	fristAbgelaufenText = "(Aufbewahrungsfrist abgelaufen)"
)

// jahrAusZeit liest das Jahr aus einem Datum, das mit JJJJ beginnt (0, wenn unlesbar).
func jahrAusZeit(s string) int {
	if len(s) < 4 {
		return 0
	}
	n, err := strconv.Atoi(s[:4])
	if err != nil {
		return 0
	}
	return n
}

// fristAbgelaufen: Ausgestellt im Jahr y, die Frist endet am 31.12. von y+aufbewahrungJahre.
func fristAbgelaufen(y, aktuell int) bool { return y > 0 && aktuell > y+aufbewahrungJahre }

// fristJahrJeAbrechnungsjahr liefert je Abrechnungsjahr das Jahr, ab dem die Aufbewahrungsfrist seiner
// Jahresunterlagen läuft: das späteste Ausstellungsjahr seiner Rechnungen (meist das Folgejahr, bei
// einer später neu ausgestellten Rechnung auch später), mindestens das Abrechnungsjahr selbst. So
// verlieren die Jahresunterlagen ihren Personenbezug nicht vor den zugehörigen Rechnungen.
func (d *Data) fristJahrJeAbrechnungsjahr() map[int]int {
	out := map[int]int{}
	for _, r := range d.Rechnungen {
		if a := r.ausstellungsjahr(); a > out[r.Jahr] {
			out[r.Jahr] = a
		}
	}
	return out
}

func fristBasis(y int, je map[int]int) int {
	if je[y] > y {
		return je[y]
	}
	return y
}

func (r *Rechnung) ausstellungsjahr() int {
	if y := jahrAusZeit(r.Ausgestellt); y > 0 {
		return y
	}
	return r.Jahr
}

// anonymisiere entfernt alle Angaben, die auf eine Person hinweisen. Gartengröße,
// Versandart und Umlage bleiben, sie sagen ohne Namen nichts über eine Person aus.
func anonymisiere(p *Paechter, text string) {
	p.Mitgliedsnr, p.Anrede, p.Name, p.Strasse, p.PLZOrt = "", "", text, "", ""
	p.WasserzaehlerNr, p.StromzaehlerNr, p.Notiz, p.Email, p.Telefon = "", "", "", "", ""
}

// entfernePerson löscht einen Pächter aus dem Datenbestand und entfernt seine Spuren, soweit
// keine Aufbewahrungspflicht besteht: Stammdatensatz, offene Zählerstände, Notizen, E-Mail und Telefon, Namen in
// Garten-Historie und Änderungsprotokoll. Rechnungen samt Jahreskopien bleiben bis zum Ende
// der Aufbewahrungsfrist erhalten (siehe bereinigeAbgelaufene). Wirkt auf d, auch für Sicherungen.
func (d *Data) entfernePerson(id string) bool {
	var name, nr string
	idx := -1
	for i, p := range d.Paechter {
		if p.ID == id {
			idx, name, nr = i, p.Name, p.Mitgliedsnr
			break
		}
	}
	if idx >= 0 {
		d.Paechter = append(d.Paechter[:idx], d.Paechter[idx+1:]...)
	}
	changed := idx >= 0
	if d.papierkorbPersonEntfernen(id) || d.kontoGelerntPersonEntfernen(id) {
		changed = true
	}
	for i := range d.GartenHistorie {
		// auch die ID: über sie ließe sich die Person mit den aufbewahrten Rechnungen wieder verknüpfen
		if e := &d.GartenHistorie[i]; e.PaechterID == id {
			e.PaechterID, e.Name, e.Mitgliedsnr, changed = "", geloeschtText, "", true
		}
	}
	for _, j := range d.Jahre {
		if a, ok := j.Ablesungen[id]; ok {
			if !j.Abgeschlossen {
				delete(j.Ablesungen, id)
				changed = true
			} else if a.Hinweis != "" {
				a.Hinweis = ""
				j.Ablesungen[id] = a
				changed = true
			}
		}
		for i := range j.Paechter {
			// Notiz und Kontaktdaten stehen nicht auf der Rechnung und unterliegen keiner Aufbewahrungspflicht
			if q := &j.Paechter[i]; q.ID == id && (q.Notiz != "" || q.Email != "" || q.Telefon != "") {
				q.Notiz, q.Email, q.Telefon, changed = "", "", "", true
			}
		}
	}
	for _, r := range d.Rechnungen {
		if r.PaechterID != id {
			continue
		}
		if r.Notiz != "" || r.Paechter.Notiz != "" || r.Paechter.Email != "" || r.Paechter.Telefon != "" {
			r.Notiz, r.Paechter.Notiz, r.Paechter.Email, r.Paechter.Telefon, changed = "", "", "", "", true
		}
		if !r.Bereinigt && r.gutschriftGruendeLeeren(geloeschtText) {
			changed = true
		}
	}
	behalten := d.Dokumente[:0]
	for _, x := range d.Dokumente {
		if x.PaechterID == id {
			changed = true
			continue
		}
		behalten = append(behalten, x)
	}
	d.Dokumente = behalten
	if d.spenderEntfernen(id) {
		changed = true
	}
	if d.nutzungPersonEntfernen(id) {
		changed = true
	}
	if d.sepaPersonEntfernen(id) {
		changed = true
	}
	if d.vzPersonEntfernen(id) {
		changed = true
	}
	if d.rundschreibenPersonEntfernen(id) {
		changed = true
	}
	if d.inventarPersonEntfernen(id) {
		changed = true
	}
	if d.kuendigungPersonEntfernen(id) {
		changed = true
	}
	if d.geburtstagPersonEntfernen(id) {
		changed = true
	}
	einsatz := d.Einsatzstunden[:0]
	for _, e := range d.Einsatzstunden {
		if e.PaechterID == id {
			changed = true
			continue
		}
		einsatz = append(einsatz, e)
	}
	d.Einsatzstunden = einsatz
	maengel := d.Maengel[:0]
	for _, m := range d.Maengel {
		if m.PaechterID == id {
			changed = true
			continue
		}
		maengel = append(maengel, m)
	}
	d.Maengel = maengel
	for i := range d.Uebergaben {
		// auch die ID (wie bei der Garten-Historie): über sie ließe sich das Protokoll mit den aufbewahrten
		// Rechnungen wieder der Person zuordnen
		u := &d.Uebergaben[i]
		if u.AltID == id {
			u.AltID, u.AltName, u.AltMitgliedsnr, u.AltAnschrift, changed = "", geloeschtText, "", "", true
		}
		if u.NeuID == id {
			u.NeuID, u.NeuName, u.NeuMitgliedsnr, u.NeuAnschrift, changed = "", geloeschtText, "", "", true
		}
	}
	if name != "" && d.schwaerzeProtokoll(nr, name) {
		changed = true
	}
	return changed
}

// schwaerzeProtokoll ersetzt Name (und »Nr Name«) in den Texten des Änderungsprotokolls.
func (d *Data) schwaerzeProtokoll(nr, name string) bool {
	changed := false
	for i := range d.AuditLog {
		t := d.AuditLog[i].Aktion
		n := t
		if nr != "" {
			n = strings.ReplaceAll(n, nr+" "+name, geloeschtText)
		}
		if len([]rune(name)) >= 3 {
			n = strings.ReplaceAll(n, name, geloeschtText)
		}
		if n != t {
			d.AuditLog[i].Aktion, changed = n, true
		}
	}
	return changed
}

// bereinigeAbgelaufene entfernt den Personenbezug aller Unterlagen, deren Aufbewahrungsfrist
// abgelaufen ist: ausgestellte Rechnungen (die PDF-Dateien liefert der Rückgabewert zum Löschen)
// und die eingefrorenen Pächterlisten abgeschlossener Jahre. Idempotent.
func (d *Data) bereinigeAbgelaufene(aktuell int) (rechnungen int, jahre int, dateien []string) {
	for _, r := range d.Rechnungen {
		if r.Bereinigt || !fristAbgelaufen(r.ausstellungsjahr(), aktuell) {
			continue
		}
		anonymisiere(&r.Paechter, fristAbgelaufenText)
		r.Notiz, r.Bereinigt, r.Einzug = "", true, nil
		r.gutschriftGruendeLeeren(fristAbgelaufenText)
		if r.Datei != "" {
			dateien = append(dateien, r.Datei)
			r.Datei = ""
		}
		rechnungen++
	}
	// Spenden: Doppel der Zuwendungsbestätigungen und Kassenunterlagen
	jahre += d.spendenBereinigen(aktuell)
	jahre += d.sepaBereinigen(aktuell)
	// Übergabeprotokolle zählen zu den Jahresunterlagen ihres Übergabejahres
	for i := range d.Uebergaben {
		if u := &d.Uebergaben[i]; u.fristAbgelaufen(aktuell) {
			u.AltName, u.AltMitgliedsnr, u.AltAnschrift = fristAbgelaufenText, "", ""
			u.NeuName, u.NeuMitgliedsnr, u.NeuAnschrift = fristAbgelaufenText, "", ""
			u.Bemerkungen, u.Schluessel = "", ""
			jahre++
		}
	}
	je := d.fristJahrJeAbrechnungsjahr()
	for key, j := range d.Jahre {
		y, err := strconv.Atoi(key)
		if err != nil || !j.Abgeschlossen || !fristAbgelaufen(fristBasis(y, je), aktuell) {
			continue
		}
		geaendert := false
		for i := range j.Paechter {
			if j.Paechter[i].Name != fristAbgelaufenText {
				anonymisiere(&j.Paechter[i], fristAbgelaufenText)
				geaendert = true
			}
		}
		for id, a := range j.Ablesungen {
			if a.Hinweis != "" {
				a.Hinweis = ""
				j.Ablesungen[id] = a
				geaendert = true
			}
		}
		if geaendert {
			jahre++
		}
	}
	return
}

// sicherungsDateien listet alle Sicherungsdateien im Sicherungsordner und im
// (optionalen) zweiten Sicherungsordner.
func (s *Store) sicherungsDateien() []string {
	dirs := []string{s.backupDir()}
	if z := strings.TrimSpace(s.d.Settings.ZweiteSicherung); z != "" {
		dirs = append(dirs, z)
	}
	var out []string
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			n := e.Name()
			if !e.IsDir() && strings.HasSuffix(n, ".json") &&
				(strings.HasPrefix(n, backupPrefix) || strings.HasPrefix(n, legacyBackupPrefix)) {
				out = append(out, filepath.Join(dir, n))
			}
		}
	}
	return out
}

// bereinigeSicherungen wendet fn auf jede Sicherung an und schreibt geänderte Dateien
// zurück. Ohne das würden gelöschte Daten in alten Sicherungen weiterleben.
// Beschädigte oder unlesbare Dateien werden nicht angefasst. Gibt die Zahl der
// geänderten Dateien zurück.
func (s *Store) bereinigeSicherungen(fn func(d *Data) bool) int {
	n := 0
	for _, f := range s.sicherungsDateien() {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var d Data
		// Sicherungen einer neueren Datenversion nicht anfassen: unbekannte Felder gingen beim
		// Zurückschreiben verloren
		if json.Unmarshal(raw, &d) != nil || d.Version > datenVersion || !fn(&d) {
			continue
		}
		out, err := json.MarshalIndent(&d, "", "  ")
		if err != nil {
			continue
		}
		if schreibeAtomar(f, out, 0o600) != nil {
			continue
		}
		n++
	}
	return n
}

// ---------------------------------------------------------------- Auskunft (Art. 15, 20 DSGVO)

type auskunftJahr struct {
	Jahr     int      `json:"jahr"`
	Zaehler  Ablesung `json:"zaehlerstaendeUndAngaben"`
	Gesperrt bool     `json:"abgeschlossen"`
}

type auskunftRechnung struct {
	Nummer        string       `json:"rechnungsnummer"`
	Jahr          int          `json:"abrechnungsjahr"`
	Version       int          `json:"version"`
	Status        string       `json:"status"`
	Ausgestellt   string       `json:"ausgestelltAm"`
	Gesamtbetrag  float64      `json:"gesamtbetrag"`
	BezahltAm     string       `json:"bezahltAm,omitempty"`
	BezahltBetrag *float64     `json:"bezahlterBetrag,omitempty"`
	Notiz         string       `json:"notiz,omitempty"`
	Bereinigt     bool         `json:"personenbezugEntfernt,omitempty"`
	Gutschriften  []Gutschrift `json:"gutschriften,omitempty"`
	Einzug        *Einzug      `json:"lastschrift,omitempty"`
}

type auskunft struct {
	Erstellt    string              `json:"erstelltAm"`
	Verantwort  string              `json:"verantwortlich"`
	Hinweis     string              `json:"hinweis"`
	Stammdaten  Paechter            `json:"stammdaten"`
	Garten      []GartenEintrag     `json:"gartenhistorie"`
	Jahre       []auskunftJahr      `json:"jahre"`
	Rechnungen  []auskunftRechnung  `json:"rechnungen"`
	Protokoll   []AuditEntry        `json:"aenderungsprotokoll"`
	Uebergaben  []Uebergabe         `json:"gartenuebergaben"`
	Dokumente   []GartenDokument    `json:"dokumente"`
	Maengel     []Mangel            `json:"maengelBeiBegehungen"`
	Einsaetze   []EinsatzStunden    `json:"stundenBeiArbeitseinsaetzen"`
	Spenden     []Spende            `json:"spenden"`
	Nutzungen   []Nutzung           `json:"nutzungBeiBegehungen"`
	Mandate     []Mandat            `json:"lastschriftmandate"`
	Lastschrift []LastschriftPosten `json:"lastschriften"`
	Vorauszahl  []Vorauszahlung     `json:"vorauszahlungen"`
	Rundschr    []string            `json:"rundschreibenAnDiePerson"`
	Inventar    []auskunftInventar  `json:"schluesselUndGeraete"`
	Kuendigung  []Kuendigung        `json:"kuendigungen"`
	Geburtstag  *Geburtstag         `json:"geburtstag,omitempty"`
	Aemter      []Amt               `json:"vereinsaemter"`
	Papierkorb  []string            `json:"imPapierkorb"`
	Bankabgl    string              `json:"bankabgleich,omitempty"`
	Aufbewahrng string              `json:"aufbewahrung"`
}

// auskunftLocked stellt alle zu einer Person gespeicherten Daten zusammen. Der Aufrufer hält s.mu.
func (s *Store) auskunftLocked(id string) (auskunft, bool) {
	var p *Paechter
	for i := range s.d.Paechter {
		if s.d.Paechter[i].ID == id {
			p = &s.d.Paechter[i]
			break
		}
	}
	if p == nil {
		return auskunft{}, false
	}
	a := auskunft{
		Erstellt:   time.Now().Format(time.RFC3339),
		Verantwort: s.d.Settings.VereinName,
		Hinweis: "Auskunft nach Art. 15 DSGVO (zugleich Datenkopie nach Art. 20 in maschinenlesbarer Form): alle zu dieser Person " +
			"im " + appName + " gespeicherten Daten.",
		Stammdaten:  *p,
		Garten:      []GartenEintrag{},
		Jahre:       []auskunftJahr{},
		Rechnungen:  []auskunftRechnung{},
		Protokoll:   []AuditEntry{},
		Uebergaben:  []Uebergabe{},
		Dokumente:   []GartenDokument{},
		Maengel:     []Mangel{},
		Einsaetze:   []EinsatzStunden{},
		Spenden:     []Spende{},
		Nutzungen:   []Nutzung{},
		Mandate:     []Mandat{},
		Lastschrift: []LastschriftPosten{},
		Vorauszahl:  []Vorauszahlung{},
		Aufbewahrng: fmt.Sprintf("Rechnungen und Jahresunterlagen werden %d Jahre ab Ende des Ausstellungsjahres aufbewahrt "+
			"(steuerrechtliche Pflicht), danach wird der Personenbezug entfernt.", aufbewahrungJahre),
	}
	for _, e := range s.d.GartenHistorie {
		if e.PaechterID == id {
			a.Garten = append(a.Garten, e)
		}
	}
	keys := make([]string, 0, len(s.d.Jahre))
	for k := range s.d.Jahre {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if ab, ok := s.d.Jahre[k].Ablesungen[id]; ok {
			y, _ := strconv.Atoi(k)
			a.Jahre = append(a.Jahre, auskunftJahr{Jahr: y, Zaehler: ab, Gesperrt: s.d.Jahre[k].Abgeschlossen})
		}
	}
	for _, r := range s.d.Rechnungen {
		if r.PaechterID == id {
			a.Rechnungen = append(a.Rechnungen, auskunftRechnung{
				Nummer: r.Nummer, Jahr: r.Jahr, Version: r.Version, Status: r.Status, Ausgestellt: r.Ausgestellt,
				Gesamtbetrag: r.Result.Gesamt, BezahltAm: r.BezahltAm, BezahltBetrag: r.BezahltBetrag, Notiz: r.Notiz, Bereinigt: r.Bereinigt, Gutschriften: r.Gutschriften, Einzug: r.Einzug,
			})
		}
	}
	for _, u := range s.d.Uebergaben {
		if u.AltID == id || u.NeuID == id {
			a.Uebergaben = append(a.Uebergaben, u)
		}
	}
	for _, x := range s.d.Dokumente {
		if x.PaechterID == id {
			a.Dokumente = append(a.Dokumente, x)
		}
	}
	for _, m := range s.d.Maengel {
		if m.PaechterID == id {
			a.Maengel = append(a.Maengel, m)
		}
	}
	for _, e := range s.d.Einsatzstunden {
		if e.PaechterID == id {
			a.Einsaetze = append(a.Einsaetze, e)
		}
	}
	for _, x := range s.d.Spenden {
		if x.PaechterID == id {
			a.Spenden = append(a.Spenden, x)
		}
	}
	for _, n := range s.d.Nutzungen {
		if n.PaechterID == id {
			a.Nutzungen = append(a.Nutzungen, n)
		}
	}
	for _, m := range s.d.Mandate {
		if m.PaechterID == id {
			a.Mandate = append(a.Mandate, m)
		}
	}
	for _, l := range s.d.Lastschriften {
		for _, x := range l.Posten {
			if x.PaechterID == id {
				a.Lastschrift = append(a.Lastschrift, x)
			}
		}
	}
	for _, v := range s.d.Vorauszahlungen {
		if v.PaechterID == id {
			a.Vorauszahl = append(a.Vorauszahl, v)
		}
	}
	a.Rundschr = s.rundschreibenFuerLocked(id)
	a.Inventar = s.inventarAuskunftLocked(id)
	if g, ok := s.d.Geburtstage[id]; ok {
		a.Geburtstag = &g
	}
	for _, k := range s.d.Kuendigungen {
		if k.PaechterID == id {
			a.Kuendigung = append(a.Kuendigung, k)
		}
	}
	for _, e := range s.d.AuditLog {
		// die Nummer nur als ganzes Wort: »5-20« steckt auch in »15-20 Meier«, und das ginge die Person nichts an
		if (p.Name != "" && strings.Contains(e.Aktion, p.Name)) || (p.Mitgliedsnr != "" && strings.Contains(" "+e.Aktion, " "+p.Mitgliedsnr+" ")) {
			a.Protokoll = append(a.Protokoll, e)
		}
	}
	// Ämter sind nur über den Namen verknüpft (frei eingetragen)
	a.Aemter = []Amt{}
	for _, x := range s.d.Aemter {
		if p.Name != "" && strings.EqualFold(strings.TrimSpace(x.Name), strings.TrimSpace(p.Name)) {
			a.Aemter = append(a.Aemter, x)
		}
	}
	a.Papierkorb = []string{}
	for _, e := range s.d.Papierkorb {
		if e.PaechterID == id {
			a.Papierkorb = append(a.Papierkorb, fmt.Sprintf("%s: %s (gelöscht am %s, wird nach %d Tagen endgültig entfernt)", papierkorbArten[e.Art], e.Titel, germanDate(e.GeloeschtAm), papierkorbTage))
		}
	}
	for _, pid := range s.d.KontoGelernt {
		if pid == id {
			a.Bankabgl = "Beim Einlesen von Kontoauszügen hat sich das Programm gemerkt, dass Zahlungen mit Ihrem Absendernamen " +
				"zu Ihnen gehören. Gespeichert ist dafür nur ein nicht umkehrbarer Prüfwert, nicht der Name selbst."
			break
		}
	}
	return a, true
}

func (a *App) handleAuskunft(w http.ResponseWriter, r *http.Request) {
	a.st.mu.Lock()
	res, ok := a.st.auskunftLocked(r.PathValue("id"))
	a.st.mu.Unlock()
	if !ok {
		writeErr(w, notFound("Pächter nicht gefunden"))
		return
	}
	raw, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		writeErr(w, err)
		return
	}
	name := safeName("Datenauskunft_"+res.Stammdaten.Mitgliedsnr, 60) + ".json"
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	dateiKopf(w, "attachment", name)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(raw)
}

// ---------------------------------------------------------------- Aufbewahrung / Bereinigung

type datenschutzInfo struct {
	AufbewahrungJahre int `json:"aufbewahrungJahre"`
	// Faellig: wie viele Unterlagen ihre Aufbewahrungsfrist überschritten haben
	FaelligRechnungen int `json:"faelligRechnungen"`
	FaelligJahre      int `json:"faelligJahre"`
	// BereinigtBisJahr: Rechnungen, die bis einschließlich diesem Jahr ausgestellt wurden, sind frei zur Bereinigung
	BereinigtBisJahr int `json:"bereinigtBisJahr"`
	// Papierkorb: Pächter, die noch auf die endgültige Löschung warten
	Papierkorb int `json:"papierkorb"`
	// WartelisteNachfragen: Einträge auf der Warteliste, deren Interesse lange nicht bestätigt wurde
	WartelisteNachfragen int `json:"wartelisteNachfragen"`
	// NaechsteFrist: Jahr, in dem die nächste noch aufbewahrte Rechnung freigegeben wird (0 = keine)
	NaechsteFrist int `json:"naechsteFrist"`
}

func (s *Store) datenschutzInfoLocked(aktuell int) datenschutzInfo {
	info := datenschutzInfo{AufbewahrungJahre: aufbewahrungJahre, BereinigtBisJahr: aktuell - aufbewahrungJahre - 1}
	for _, r := range s.d.Rechnungen {
		if r.Bereinigt {
			continue
		}
		y := r.ausstellungsjahr()
		if fristAbgelaufen(y, aktuell) {
			info.FaelligRechnungen++
		} else if y > 0 {
			if f := y + aufbewahrungJahre + 1; info.NaechsteFrist == 0 || f < info.NaechsteFrist {
				info.NaechsteFrist = f
			}
		}
	}
	je := s.d.fristJahrJeAbrechnungsjahr()
	for key, j := range s.d.Jahre {
		y, err := strconv.Atoi(key)
		if err != nil || !j.Abgeschlossen || !fristAbgelaufen(fristBasis(y, je), aktuell) {
			continue
		}
		for _, p := range j.Paechter {
			if p.Name != fristAbgelaufenText {
				info.FaelligJahre++
				break
			}
		}
	}
	for _, u := range s.d.Uebergaben {
		if u.fristAbgelaufen(aktuell) {
			info.FaelligJahre++
		}
	}
	for _, x := range s.d.Spenden {
		if x.fristVorbei(aktuell) {
			info.FaelligJahre++
		}
	}
	for _, l := range s.d.Lastschriften {
		if l.fristVorbei(aktuell) {
			info.FaelligJahre++
		}
	}
	for _, p := range s.d.Paechter {
		if p.Geloescht {
			info.Papierkorb++
		}
	}
	heute := time.Now()
	for _, b := range s.d.Warteliste {
		if b.nachfragen(heute) {
			info.WartelisteNachfragen++
		}
	}
	return info
}

func (a *App) handleDatenschutz(w http.ResponseWriter, r *http.Request) {
	a.st.mu.Lock()
	info := a.st.datenschutzInfoLocked(time.Now().Year())
	a.st.mu.Unlock()
	writeJSON(w, 200, info)
}

func (a *App) handleBereinigen(w http.ResponseWriter, r *http.Request) {
	aktuell := time.Now().Year()
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	rechnungen, jahre, dateien := a.st.d.bereinigeAbgelaufene(aktuell)
	if rechnungen == 0 && jahre == 0 {
		writeJSON(w, 200, map[string]int{"rechnungen": 0, "jahre": 0, "dateien": 0, "sicherungen": 0})
		return
	}
	a.st.audit("Aufbewahrungsfrist abgelaufen: Personenbezug von %d Rechnung(en) und %d Jahresunterlage(n) entfernt", rechnungen, jahre)
	if err := a.st.saveLocked(); err != nil {
		writeErr(w, err)
		return
	}
	geloescht := 0
	for _, rel := range dateien {
		// dieselbe strenge Prüfung wie beim Öffnen: nur gewöhnliche .pdf-Dateien im Rechnungsordner,
		// keine Verweise (Symlinks); der Pfad stammt aus der Datendatei und gilt nicht als vertrauenswürdig
		full, err := a.rechnungsDatei(rel)
		if err != nil {
			continue
		}
		if fi, err := os.Lstat(full); err == nil && fi.Mode().IsRegular() && os.Remove(full) == nil {
			geloescht++
		}
	}
	a.st.leereDruckOrdner() // abgeleitete Druckdateien enthalten dieselben Angaben
	sicherungen := a.st.bereinigeSicherungen(func(d *Data) bool {
		r, j, _ := d.bereinigeAbgelaufene(aktuell)
		return r > 0 || j > 0
	})
	writeJSON(w, 200, map[string]int{"rechnungen": rechnungen, "jahre": jahre, "dateien": geloescht, "sicherungen": sicherungen})
}
