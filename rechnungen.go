package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	statusGueltig = "gueltig"
	statusErsetzt = "ersetzt"
)

// Rechnung ist eine ausgestellte (festgeschriebene) Rechnung. Sie enthält eine
// vollständige Kopie aller Werte von damals. Spätere Änderungen an Preisen,
// Pächterdaten oder Zählerständen verändern sie nicht.
type Rechnung struct {
	ID          string   `json:"id"`
	Jahr        int      `json:"jahr"`
	PaechterID  string   `json:"paechterId"`
	Nummer      string   `json:"nummer"`
	Version     int      `json:"version"`
	Status      string   `json:"status"` // gueltig | ersetzt
	Ausgestellt string   `json:"ausgestellt"`
	Datei       string   `json:"datei"` // relativ zum Datenordner
	Settings    Settings `json:"settings"`
	Paechter    Paechter `json:"paechter"`
	Ablesung    Ablesung `json:"ablesung"`
	Result      Result   `json:"result"`

	// Zahlungsstand (kann jederzeit geändert werden, gehört nicht zur festgeschriebenen Rechnung)
	BezahltAm     string   `json:"bezahltAm,omitempty"`     // JJJJ-MM-TT, leer = offen
	BezahltBetrag *float64 `json:"bezahltBetrag,omitempty"` // leer = voller Betrag
	Notiz         string   `json:"notiz,omitempty"`

	// Bereinigt: Aufbewahrungsfrist abgelaufen, Personenbezug entfernt, PDF-Datei gelöscht.
	// Die Beträge bleiben für die Statistik, die Rechnung selbst lässt sich nicht mehr drucken.
	Bereinigt bool `json:"bereinigt,omitempty"`

	// EmailAm: wann die E-Mail zu dieser Rechnung zuletzt im E-Mail-Programm vorbereitet wurde (RFC3339).
	// Ob sie wirklich abgeschickt wurde, weiß das Programm nicht.
	EmailAm string `json:"emailAm,omitempty"`
	// PostAm: wann die Rechnung mit dem Postversand-Stapel gedruckt wurde (RFC3339).
	PostAm string `json:"postAm,omitempty"`

	// Mahnungen: bisher erstellte Zahlungserinnerungen und Mahnungen (Stufe 1 bis 3) samt Zahlungsfrist
	Mahnungen []Mahnung `json:"mahnungen,omitempty"`

	// Gutschriften: nachträgliche Korrekturen der ausgestellten Rechnung (siehe gutschrift.go). Die Rechnung selbst
	// bleibt unverändert; der zu zahlende Betrag sinkt um die Summe der Gutschriften.
	Gutschriften []Gutschrift `json:"gutschriften,omitempty"`

	// Ratenplan: vereinbarte Teilzahlungen (siehe ratenplan.go); leer = alles zum Zahlungsziel
	Ratenplan []Rate `json:"ratenplan,omitempty"`

	// Einzug: steht auf der Rechnung statt der Bitte um Überweisung (siehe einzug.go); festgeschrieben beim Ausstellen
	Einzug *Einzug `json:"einzug,omitempty"`
}

// Mahnung vermerkt, wann welche Stufe erstellt und bis wann Zahlung verlangt wurde.
type Mahnung struct {
	Stufe int    `json:"stufe"` // 1 Zahlungserinnerung, 2 Mahnung, 3 letzte Mahnung
	Datum string `json:"datum"`
	Frist string `json:"frist"`
}

var mahnTitel = []string{"", "Zahlungserinnerung", "Mahnung", "Letzte Mahnung"}

// naechsteMahnstufe ist die Stufe der nächsten Mahnung (höchstens 3).
func (r *Rechnung) naechsteMahnstufe() int { return min(len(r.Mahnungen)+1, 3) }

// issuedInfo beschreibt die gültige Rechnung eines Pächters im aktuellen Jahr.
type issuedInfo struct {
	ID          string  `json:"id"`
	Nummer      string  `json:"nummer"`
	Version     int     `json:"version"`
	Ausgestellt string  `json:"ausgestellt"`
	Gesamt      float64 `json:"gesamt"`
	Geaendert   bool    `json:"geaendert"` // Werte weichen seit der Ausstellung ab
	EmailAm     string  `json:"emailAm,omitempty"`
}

// archiveEntry ist eine Zeile im Rechnungsarchiv.
type archiveEntry struct {
	ID          string  `json:"id"`
	Jahr        int     `json:"jahr"`
	Mitgliedsnr string  `json:"mitgliedsnr"`
	Name        string  `json:"name"`
	Nummer      string  `json:"nummer"`
	Version     int     `json:"version"`
	Status      string  `json:"status"`
	Ausgestellt string  `json:"ausgestellt"`
	Gesamt      float64 `json:"gesamt"`
	Datei       string  `json:"datei"`

	// Versand: Versandart laut ausgestellter Rechnung (steht auf dem Papier), nicht laut aktuellen Stammdaten
	Versand       string       `json:"versand"`
	Faellig       string       `json:"faellig"`
	BezahltAm     string       `json:"bezahltAm"`
	BezahltBetrag *float64     `json:"bezahltBetrag"`
	Notiz         string       `json:"notiz"`
	EmailAm       string       `json:"emailAm,omitempty"`
	PostAm        string       `json:"postAm,omitempty"`
	Mahnungen     []Mahnung    `json:"mahnungen,omitempty"`
	Gutschriften  []Gutschrift `json:"gutschriften,omitempty"`
	Ratenplan     []Rate       `json:"ratenplan,omitempty"`
	Einzug        bool         `json:"einzug,omitempty"` // offen und wird nach heutigem Stand per Lastschrift eingezogen
}

func archiveEntryFrom(r *Rechnung) archiveEntry {
	return archiveEntry{
		ID: r.ID, Jahr: r.Jahr, Mitgliedsnr: r.Paechter.Mitgliedsnr, Name: r.Paechter.Name, Nummer: r.Nummer,
		Version: r.Version, Status: r.Status, Ausgestellt: r.Ausgestellt, Gesamt: r.Result.Gesamt, Datei: r.Datei,
		Versand: r.Paechter.Versand, Faellig: faelligAm(r), BezahltAm: r.BezahltAm, BezahltBetrag: r.BezahltBetrag, Notiz: r.Notiz,
		EmailAm: r.EmailAm, PostAm: r.PostAm, Mahnungen: r.Mahnungen, Gutschriften: r.Gutschriften, Ratenplan: r.Ratenplan,
	}
}

// archiveAllLocked liefert das gesamte Rechnungsarchiv über alle Jahre, neuestes
// Jahr zuerst, für die Archivsuche. Der Aufrufer hält s.mu.
func (s *Store) archiveAllLocked() []archiveEntry {
	out := make([]archiveEntry, 0, len(s.d.Rechnungen))
	for _, r := range s.d.Rechnungen {
		out = append(out, archiveEntryFrom(r))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Jahr != out[j].Jahr {
			return out[i].Jahr > out[j].Jahr
		}
		if out[i].Mitgliedsnr != out[j].Mitgliedsnr {
			return natLess(out[i].Mitgliedsnr, out[j].Mitgliedsnr)
		}
		return out[i].Version < out[j].Version
	})
	return out
}

// offeneAndererJahreLocked liefert alle noch nicht voll bezahlten, gültigen Rechnungen (ohne Guthaben)
// der Jahre außer year, ältestes Jahr zuerst. Der Aufrufer hält s.mu.
func (s *Store) offeneAndererJahreLocked(year int) []archiveEntry {
	heute := time.Now()
	out := []archiveEntry{}
	for _, r := range s.d.Rechnungen {
		if r.Jahr == year || r.Status != statusGueltig || r.Result.Gesamt < 0 || r.Bereinigt || openAmount(r) <= 0.004 {
			continue
		}
		e := archiveEntryFrom(r)
		e.Einzug = s.rechnungsEinzugLocked(r, heute) != nil
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Jahr != out[j].Jahr {
			return out[i].Jahr < out[j].Jahr
		}
		return natLess(out[i].Mitgliedsnr, out[j].Mitgliedsnr)
	})
	return out
}

// archiveViewLocked liefert die gültigen Rechnungen je Pächter und das Archiv
// des Jahres. Der Aufrufer hält s.mu.
func (s *Store) archiveViewLocked(v yearView) (map[string]issuedInfo, []archiveEntry) {
	heute := time.Now()
	issued := map[string]issuedInfo{}
	archive := []archiveEntry{}
	pByID := map[string]Paechter{}
	for _, p := range v.Paechter {
		pByID[p.ID] = p
	}
	for _, r := range s.d.Rechnungen {
		if r.Jahr != v.Jahr {
			continue
		}
		einzug := s.rechnungsEinzugLocked(r, heute) != nil
		eintrag := archiveEntryFrom(r)
		eintrag.Einzug = einzug
		archive = append(archive, eintrag)
		if r.Status != statusGueltig {
			continue
		}
		info := issuedInfo{ID: r.ID, Nummer: r.Nummer, Version: r.Version, Ausgestellt: r.Ausgestellt, Gesamt: r.Result.Gesamt, EmailAm: r.EmailAm}
		if p, ok := pByID[r.PaechterID]; ok {
			vs := v.Settings
			if r.Ablesung.Schluss != "" {
				// Schlussrechnungen tragen ihr eigenes Rechnungsdatum und Zahlungsziel (siehe schlussSettings)
				vs.Rechnungsdatum, vs.Zahlungsziel = r.Settings.Rechnungsdatum, r.Settings.Zahlungsziel
			}
			info.Geaendert = !reflect.DeepEqual(r.Settings, vs) ||
				!reflect.DeepEqual(aufRechnung(r.Paechter), aufRechnung(p)) ||
				!reflect.DeepEqual(r.Ablesung, v.Ablesungen[r.PaechterID]) ||
				// die Rechnung kündigt einen Einzug an, das Mandat gilt aber nicht mehr
				(r.Einzug != nil && openAmount(r) > 0.005 && len(r.Ratenplan) == 0 && s.einzugLocked(r.PaechterID, r.Settings.Zahlungsziel, heute) == nil)
		} else {
			info.Geaendert = true // Pächter wurde inzwischen gelöscht
		}
		issued[r.PaechterID] = info
	}
	sort.SliceStable(archive, func(i, j int) bool {
		if archive[i].Mitgliedsnr != archive[j].Mitgliedsnr {
			return natLess(archive[i].Mitgliedsnr, archive[j].Mitgliedsnr)
		}
		return archive[i].Version < archive[j].Version
	})
	return issued, archive
}

// aufRechnung blendet die Pächterangaben aus, die nicht auf der Rechnung stehen (Notiz, Kontakt,
// Papierkorb-Vermerk). Wer nachträglich eine E-Mail-Adresse oder Notiz einträgt, ändert die
// Rechnung nicht und soll nicht zum Neu-Ausstellen aufgefordert werden.
func aufRechnung(p Paechter) Paechter {
	p.Notiz, p.Email, p.Telefon, p.Geloescht, p.GeloeschtAm, p.AusgeschiedenAm = "", "", "", false, "", ""
	return p
}

// natLess sortiert Mitgliedsnummern natürlich (10-2 vor 10-10).
func natLess(a, b string) bool {
	as, bs := strings.Split(a, "-"), strings.Split(b, "-")
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, e1 := strconv.Atoi(as[i])
		y, e2 := strconv.Atoi(bs[i])
		if e1 == nil && e2 == nil {
			if x != y {
				return x < y
			}
			continue
		}
		if as[i] != bs[i] {
			return as[i] < bs[i]
		}
	}
	if len(as) != len(bs) {
		return len(as) < len(bs)
	}
	return a < b
}

func (s *Store) validInvoiceLocked(year int, paechterID string) *Rechnung {
	for _, r := range s.d.Rechnungen {
		if r.Jahr == year && r.PaechterID == paechterID && r.Status == statusGueltig {
			return r
		}
	}
	return nil
}

type issueReq struct {
	IDs     []string `json:"ids"`     // leer = alle offenen
	Replace bool     `json:"replace"` // bereits ausgestellte Rechnung ersetzen (nur Admin)
}

type issueSkip struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ersetzenGesperrt: Zahlung und Gutschriften wandern beim Neu-Ausstellen auf die neue Rechnung. Wird aus einer bezahlten
// Forderung ein Guthaben (oder umgekehrt), zählte die Kasse die Zahlung mit falschem Vorzeichen; ist die neue Rechnung
// kleiner als die Gutschriften, bliebe ein negativer Betrag. Dann lieber nicht ersetzen. Leer = erlaubt.
func ersetzenGesperrt(alt *Rechnung, neu float64) string {
	gs := gutschriftSumme(alt)
	switch {
	case (alt.Result.Gesamt < 0) != (neu < 0) && paidAmount(alt) > 0:
		return fmt.Sprintf("ist schon mit %s als bezahlt vermerkt, neu ergäben sich %s. Bitte stattdessen eine Gutschrift schreiben oder zuerst die Zahlung zurücknehmen", fmtEUR(paidAmount(alt)), fmtEUR(neu))
	case gs > 0 && neu < gs:
		return fmt.Sprintf("hat schon Gutschriften über %s, neu ergäben sich nur %s. Bitte zuerst die Gutschrift zurücknehmen", fmtEUR(gs), fmtEUR(neu))
	}
	return ""
}

// handleIssue stellt Rechnungen aus: Werte einfrieren, PDF-Datei schreiben,
// Eintrag im Archiv speichern.
func (a *App) handleIssue(w http.ResponseWriter, r *http.Request) {
	var req issueReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, err)
		return
	}
	if req.Replace && !a.isAdmin(r) {
		writeErr(w, apiError{http.StatusForbidden, "Zum Ersetzen einer ausgestellten Rechnung bitte im Admin-Bereich anmelden"})
		return
	}
	year := a.yearParam(r)
	a.imu.Lock()
	defer a.imu.Unlock()

	type job struct {
		p   Paechter
		ab  Ablesung
		set Settings
		res Result
		ein *Einzug
	}
	var jobs []job
	skipped := []issueSkip{}
	a.st.mu.Lock()
	v, ok := a.st.viewLocked(year)
	if !ok {
		a.st.mu.Unlock()
		writeErr(w, notFound("Jahr nicht gefunden"))
		return
	}
	want := map[string]bool{}
	for _, id := range req.IDs {
		want[id] = true
	}
	for _, p := range v.Paechter {
		if len(want) > 0 && !want[p.ID] {
			continue
		}
		label := p.Mitgliedsnr + " " + p.Name
		ab := clone(v.Ablesungen[p.ID])
		res := calculate(v.Settings, p, ab)
		if !res.Vollstaendig {
			skipped = append(skipped, issueSkip{label, res.Status})
			continue
		}
		if old := a.st.validInvoiceLocked(year, p.ID); old != nil {
			if !req.Replace {
				if len(want) > 0 {
					skipped = append(skipped, issueSkip{label, "ist schon ausgestellt"})
				}
				continue
			}
			if grund := ersetzenGesperrt(old, res.Gesamt); grund != "" {
				skipped = append(skipped, issueSkip{label, grund})
				continue
			}
		}
		j := job{p: p, ab: ab, set: schlussSettings(v.Settings, ab, time.Now()), res: res}
		if res.Gesamt > 0 {
			j.ein = a.st.einzugLocked(p.ID, j.set.Zahlungsziel, time.Now())
		}
		jobs = append(jobs, j)
	}
	a.st.mu.Unlock()

	dir := filepath.Join(a.st.dir, "Rechnungen", strconv.Itoa(year))
	if len(jobs) > 0 {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			writeErr(w, err)
			return
		}
	}
	type done struct {
		rec *Rechnung
	}
	var made []done
	names := []string{}
	for _, j := range jobs {
		pdf, err := buildInvoice(j.set, j.p, j.ab, j.res, j.ein)
		if err != nil {
			skipped = append(skipped, issueSkip{j.p.Mitgliedsnr + " " + j.p.Name, err.Error()})
			continue
		}
		a.st.mu.Lock()
		version := 1
		for _, o := range a.st.d.Rechnungen {
			if o.Jahr == year && o.PaechterID == j.p.ID && o.Version >= version {
				version = o.Version + 1
			}
		}
		a.st.mu.Unlock()
		name := invoiceFileName(j.set, j.p)
		if version > 1 {
			name = strings.TrimSuffix(name, ".pdf") + "_v" + strconv.Itoa(version) + ".pdf"
		}
		if err := os.WriteFile(filepath.Join(dir, name), pdf, 0o600); err != nil {
			skipped = append(skipped, issueSkip{j.p.Mitgliedsnr + " " + j.p.Name, err.Error()})
			continue
		}
		rec := &Rechnung{
			ID: newID(), Jahr: year, PaechterID: j.p.ID, Nummer: invoiceNumber(j.set, j.p), Version: version,
			Status: statusGueltig, Ausgestellt: time.Now().Format(time.RFC3339),
			Datei:    filepath.ToSlash(filepath.Join("Rechnungen", strconv.Itoa(year), name)),
			Settings: j.set, Paechter: j.p, Ablesung: j.ab, Result: j.res, Einzug: j.ein,
		}
		made = append(made, done{rec})
		names = append(names, name)
	}

	if len(made) > 0 {
		a.st.mu.Lock()
		a.st.snapshotBackup("vor-Rechnungsausstellung")
		ersetzt := 0
		for _, m := range made {
			for _, o := range a.st.d.Rechnungen {
				if o.Jahr == year && o.PaechterID == m.rec.PaechterID && o.Status == statusGueltig {
					o.Status = statusErsetzt
					// Zahlungsvermerk übernehmen, und zwar mit dem tatsächlich gezahlten Betrag: »voll bezahlt« galt
					// für den alten Betrag. Ist der neue höher, bleibt der Rest offen; ist er niedriger, entsteht ein Guthaben.
					m.rec.Notiz, m.rec.Gutschriften = o.Notiz, o.Gutschriften
					m.rec.BezahltAm, m.rec.BezahltBetrag = o.BezahltAm, nil
					if o.BezahltAm != "" {
						if bezahlt := paidAmount(o); bezahlt != zuZahlen(m.rec) {
							m.rec.BezahltBetrag = &bezahlt
						}
					}
					ersetzt++
				}
			}
			a.st.d.Rechnungen = append(a.st.d.Rechnungen, m.rec)
		}
		if ersetzt > 0 {
			a.st.audit("Rechnungen %d ausgestellt: %d, davon %d neu ausgestellt (ersetzt)", year, len(made), ersetzt)
		} else {
			a.st.audit("Rechnungen %d ausgestellt: %d", year, len(made))
		}
		err := a.st.saveLocked()
		a.st.mu.Unlock()
		if err != nil {
			writeErr(w, err)
			return
		}
	}
	writeJSON(w, 200, map[string]any{"folder": dir, "created": names, "skipped": skipped})
}

// handleArchivAlle liefert das Rechnungsarchiv über alle Jahre, für die Suche
// im Archiv (z. B. »wann wurde dieser Pächter zuletzt abgerechnet«).
func (a *App) handleArchivAlle(w http.ResponseWriter, r *http.Request) {
	a.st.mu.Lock()
	out := a.st.archiveAllLocked()
	a.st.mu.Unlock()
	writeJSON(w, 200, out)
}

// handleArchivePDF liefert eine ausgestellte Rechnung. Das PDF wird aus den
// eingefrorenen Werten erzeugt und ist damit unabhängig von späteren Änderungen.
func (a *App) handleArchivePDF(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSuffix(r.PathValue("id"), ".pdf")
	var rec Rechnung
	found := false
	a.st.mu.Lock()
	for _, x := range a.st.d.Rechnungen {
		if x.ID == id {
			rec, found = *x, true
			break
		}
	}
	a.st.mu.Unlock()
	if !found {
		writeErr(w, notFound("Rechnung nicht im Archiv gefunden"))
		return
	}
	if rec.Bereinigt {
		writeErr(w, apiError{http.StatusGone, "Die Aufbewahrungsfrist dieser Rechnung ist abgelaufen, der Personenbezug wurde entfernt"})
		return
	}
	pdf, err := buildInvoice(rec.Settings, rec.Paechter, rec.Ablesung, rec.Result, rec.Einzug)
	if err != nil {
		writeErr(w, bad(err.Error()))
		return
	}
	name := invoiceFileName(rec.Settings, rec.Paechter)
	if rec.Version > 1 {
		name = strings.TrimSuffix(name, ".pdf") + "_v" + strconv.Itoa(rec.Version) + ".pdf"
	}
	w.Header().Set("Content-Type", "application/pdf")
	dateiKopf(w, "inline", name)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(pdf)
}

// openAmount ist der noch offene Betrag einer Rechnung (immer positiv; bei
// einem Guthaben der noch nicht ausgezahlte Betrag).
func openAmount(r *Rechnung) float64 {
	total := zuZahlen(r)
	if r.BezahltAm == "" {
		return total
	}
	paid := total
	if r.BezahltBetrag != nil {
		paid = *r.BezahltBetrag
	}
	return round2(total - paid)
}

// paidAmount ist der bereits gezahlte Betrag einer Rechnung (0, solange nichts
// vermerkt ist).
func paidAmount(r *Rechnung) float64 {
	if r.BezahltAm == "" {
		return 0
	}
	if r.BezahltBetrag != nil {
		return *r.BezahltBetrag
	}
	return zuZahlen(r)
}

type paymentReq struct {
	BezahltAm     string   `json:"bezahltAm"`
	BezahltBetrag *float64 `json:"bezahltBetrag"`
	Notiz         string   `json:"notiz"`
}

// zahlungsText beschreibt den Zahlungsvermerk einer Rechnung fürs Änderungsprotokoll, leer = nicht bezahlt.
func zahlungsText(x *Rechnung) string {
	if x.BezahltAm == "" {
		return ""
	}
	betrag := zuZahlen(x)
	if x.BezahltBetrag != nil {
		betrag = *x.BezahltBetrag
	}
	return fmtEUR(betrag) + " am " + germanDate(x.BezahltAm)
}

// handlePayment vermerkt Zahlungseingang (oder nimmt ihn zurück).
func (a *App) handlePayment(w http.ResponseWriter, r *http.Request) {
	var req paymentReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, err)
		return
	}
	req.BezahltAm = strings.TrimSpace(req.BezahltAm)
	if req.BezahltAm != "" {
		if _, err := parseDate(req.BezahltAm); err != nil {
			writeErr(w, bad("Bitte ein gültiges Datum angeben"))
			return
		}
	}
	if !validNumPtr(req.BezahltBetrag) {
		writeErr(w, bad("Bitte einen gültigen Betrag angeben (0 oder mehr)"))
		return
	}
	id := r.PathValue("id")
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	for _, x := range a.st.d.Rechnungen {
		if x.ID != id {
			continue
		}
		if x.Status != statusGueltig && req.BezahltAm != "" {
			writeErr(w, bad("Diese Rechnung wurde neu ausgestellt. Bitte die Zahlung bei der aktuellen Rechnung eintragen"))
			return
		}
		vorher := zahlungsText(x)
		if req.BezahltAm == "" {
			x.BezahltAm, x.BezahltBetrag = "", nil
		} else {
			x.BezahltAm = req.BezahltAm
			x.BezahltBetrag = nil
			if req.BezahltBetrag != nil {
				b := round2(*req.BezahltBetrag)
				if b != zuZahlen(x) {
					x.BezahltBetrag = &b // nur bei Teil- oder Mehrzahlung speichern
				}
			}
		}
		x.Notiz = trim(req.Notiz, 200)
		// Zahlungen bestimmen den Kassenstand: jede Änderung gehört ins Änderungsprotokoll (ohne Namen, nur Nummer)
		if nachher := zahlungsText(x); nachher != vorher {
			switch {
			case x.BezahltAm == "":
				a.st.audit("Zahlung entfernt: Rechnung %s (vorher %s)", x.Nummer, vorher)
			case vorher == "":
				a.st.audit("Zahlung eingetragen: Rechnung %s, %s", x.Nummer, nachher)
			default:
				a.st.audit("Zahlung geändert: Rechnung %s, %s (vorher %s)", x.Nummer, nachher, vorher)
			}
		}
		if err := a.st.saveLocked(); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "offen": openAmount(x)})
		return
	}
	writeErr(w, notFound("Rechnung nicht gefunden"))
}

// handleMahnung erzeugt eine Zahlungserinnerung (Mahnung) für ausgewählte
// offene Rechnungen. Es wird nie automatisch nach einer festen Frist gemahnt,
// sondern immer nur für die Rechnungen, die der Vorstand selbst anhakt und
// auswählt. Bei genau einer Auswahl kommt ein einzelnes PDF zurück, bei
// mehreren ein ZIP mit einer Mahnung pro Pächter.
func (a *App) handleMahnung(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs       []string `json:"ids"`
		Frist     string   `json:"frist"`     // bis wann gezahlt werden soll; leer = 14 Tage ab heute
		Vermerken bool     `json:"vermerken"` // Mahnung als verschickt vermerken (nächste Stufe, Cockpit)
		// auch Rechnungen mahnen, die per Lastschrift eingezogen werden (die Oberfläche fragt vorher nach)
		TrotzLastschrift bool `json:"trotzLastschrift"`
	}
	if err := readJSON(w, r, &in); err != nil {
		writeErr(w, err)
		return
	}
	if len(in.IDs) == 0 {
		writeErr(w, bad("Bitte mindestens eine Rechnung auswählen"))
		return
	}
	heute := time.Now().Format("2006-01-02")
	if _, err := parseDate(in.Frist); err != nil || in.Frist < heute {
		in.Frist = time.Now().AddDate(0, 0, 14).Format("2006-01-02")
	}
	// Die PDFs entstehen ohne Datensperre: deshalb Kopien der Rechnungen, keine Zeiger in die Daten
	type mahnJob struct {
		settings Settings
		p        Paechter
		rec      Rechnung
		stufe    int
	}
	var jobs []mahnJob
	schon := map[string]bool{}
	ohneRate := 0
	var einziehen []string
	a.st.mu.Lock()
	for _, id := range in.IDs {
		if schon[id] {
			continue // doppelt ausgewählt: nur eine Mahnung
		}
		schon[id] = true
		for _, x := range a.st.d.Rechnungen {
			if x.ID != id {
				continue
			}
			if x.Status != statusGueltig || x.Bereinigt {
				continue
			}
			if x.Result.Gesamt < 0 || openAmount(x) <= 0 {
				continue // Guthaben oder schon vollständig bezahlt: keine Mahnung nötig
			}
			if faelligerBetrag(x, heute) <= 0.004 {
				ohneRate++ // Ratenplan: noch keine Rate überfällig
				continue
			}
			if !in.TrotzLastschrift && a.st.rechnungsEinzugLocked(x, time.Now()) != nil {
				einziehen = append(einziehen, x.Nummer)
				continue
			}
			// Bankverbindung und Rechnungsdaten wie ausgestellt, die Brieftexte aber von heute (die Mahnung entsteht jetzt)
			set := x.Settings
			set.Brieftexte = a.st.d.Settings.Brieftexte
			jobs = append(jobs, mahnJob{settings: set, p: a.st.mitAktuellerAnschriftLocked(x), rec: *x, stufe: x.naechsteMahnstufe()})
		}
	}
	a.st.mu.Unlock()
	if len(einziehen) > 0 { // nicht stillschweigend weglassen: der Vorstand soll es wissen
		writeErr(w, bad(fmt.Sprintf("Per Lastschrift eingezogen wird: %s. Eine Mahnung würde um Überweisung bitten – bitte einziehen oder das Mahnen ausdrücklich bestätigen", strings.Join(einziehen, ", "))))
		return
	}
	if len(jobs) == 0 && ohneRate > 0 {
		writeErr(w, bad("Nach dem Ratenplan ist noch keine Rate überfällig – es gibt nichts zu mahnen"))
		return
	}
	if len(jobs) == 0 {
		writeErr(w, bad("Für die Auswahl gibt es keine offene Forderung, die gemahnt werden kann"))
		return
	}
	sort.SliceStable(jobs, func(i, j int) bool { return natLess(jobs[i].p.Mitgliedsnr, jobs[j].p.Mitgliedsnr) })

	type built struct {
		name string
		pdf  []byte
	}
	var out []built
	for _, j := range jobs {
		pdf, err := buildMahnung(j.settings, j.p, &j.rec, j.stufe, in.Frist)
		if err != nil {
			writeErr(w, bad(j.p.Name+": "+err.Error()))
			return
		}
		out = append(out, built{safeName(strings.ReplaceAll(mahnTitel[j.stufe], " ", "")+"_"+invoiceNumber(j.settings, j.p)+"_"+j.p.Name, 80) + ".pdf", pdf})
	}

	if in.Vermerken {
		a.st.mu.Lock()
		for _, j := range jobs {
			if x := a.st.rechnungLocked(j.rec.ID); x != nil {
				x.Mahnungen = append(x.Mahnungen, Mahnung{Stufe: j.stufe, Datum: heute, Frist: in.Frist})
			}
		}
		a.st.audit("%d Mahnung(en) erstellt", len(jobs))
		err := a.st.saveLocked()
		a.st.mu.Unlock()
		if err != nil {
			writeErr(w, err)
			return
		}
	}
	if len(out) == 1 {
		w.Header().Set("Content-Type", "application/pdf")
		dateiKopf(w, "inline", out[0].name)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(out[0].pdf)
		return
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range out {
		zf, err := zw.Create(f.name)
		if err != nil {
			writeErr(w, err)
			return
		}
		if _, err := zf.Write(f.pdf); err != nil {
			writeErr(w, err)
			return
		}
	}
	if err := zw.Close(); err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	dateiKopf(w, "attachment", "Mahnungen.zip")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

// icsUID: IDs stammen aus den Daten (auch aus eingespielten Sicherungen) – nur harmlose Zeichen in die UID-Zeile,
// damit keine eigenen Kalenderzeilen eingeschleust werden können.
func icsUID(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return -1
	}, s)
}

// icsEscape maskiert Sonderzeichen nach RFC 5545 (Komma, Semikolon, Backslash,
// Zeilenumbruch) für Text-Felder in einer .ics-Datei.
func icsEscape(s string) string {
	// Zeilenumbrüche in jeder Form (auch ein einzelnes CR) maskieren und übrige Steuerzeichen entfernen,
	// damit ein Name aus den Daten keine eigenen Kalender-Einträge oder Felder einschleusen kann
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)
	s = strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\n' || r == 0x7f {
			return -1
		}
		return r
	}, s)
	r := strings.NewReplacer("\\", "\\\\", ";", "\\;", ",", "\\,", "\n", "\\n")
	return r.Replace(s)
}

// handleICSExport liefert die Fälligkeitstermine der noch offenen Rechnungen
// eines Jahres als Kalenderdatei (.ics) zum Import in den eigenen Kalender.
func (a *App) handleICSExport(w http.ResponseWriter, r *http.Request) {
	year := a.yearParam(r)
	a.st.mu.Lock() // bis die Datei fertig ist: list zeigt auf die Rechnungen in den Daten
	defer a.st.mu.Unlock()
	var list []*Rechnung
	for _, x := range a.st.d.Rechnungen {
		if x.Jahr == year && x.Status == statusGueltig && x.Result.Gesamt >= 0 && openAmount(x) > 0 {
			list = append(list, x)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return natLess(list[i].Paechter.Mitgliedsnr, list[j].Paechter.Mitgliedsnr) })

	var b strings.Builder
	fmt.Fprintf(&b, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//%s//DE\r\nCALSCALE:GREGORIAN\r\n", appName)
	now := time.Now().UTC().Format("20060102T150405Z")
	for _, x := range list {
		due := strings.ReplaceAll(faelligAm(x), "-", "") // mit Ratenplan: die nächste offene Rate
		if due == "" {
			continue
		}
		titel, was, betrag := "Zahlungsziel", "", openAmount(x)
		if nr, rate := naechsteRate(x); nr > 0 {
			titel, betrag = fmt.Sprintf("Rate %d von %d", nr, len(x.Ratenplan)), rate
			was = fmt.Sprintf(", Rate %s", fmtEUR(rate))
		}
		b.WriteString("BEGIN:VEVENT\r\n")
		fmt.Fprintf(&b, "UID:%s@%s\r\n", icsUID(x.ID), appID)
		fmt.Fprintf(&b, "DTSTAMP:%s\r\n", now)
		fmt.Fprintf(&b, "DTSTART;VALUE=DATE:%s\r\n", due)
		fmt.Fprintf(&b, "SUMMARY:%s\r\n", icsEscape(fmt.Sprintf("%s %s %s (%s)", titel, x.Paechter.Mitgliedsnr, x.Paechter.Name, fmtEUR(betrag))))
		fmt.Fprintf(&b, "DESCRIPTION:%s\r\n", icsEscape(fmt.Sprintf("Rechnung %s%s, offener Betrag %s", x.Nummer, was, fmtEUR(openAmount(x)))))
		b.WriteString("END:VEVENT\r\n")
	}
	b.WriteString("END:VCALENDAR\r\n")

	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	dateiKopf(w, "attachment", fmt.Sprintf("Faelligkeiten_%d.ics", year))
	_, _ = w.Write([]byte(b.String()))
}

// handlePaymentsExport liefert die Zahlungsübersicht des Jahres als Excel-Datei.
func (a *App) handlePaymentsExport(w http.ResponseWriter, r *http.Request) {
	year := a.yearParam(r)
	onlyOpen := r.URL.Query().Get("nur") == "offen"
	head := []string{"Mitgliedsnr.", "Name", "Rechnungs-Nr.", "Betrag (€)", "Fällig am", "Bezahlt am", "Bezahlt (€)", "Noch offen (€)", "Notiz"}
	rows := [][]xCell{}
	hdr := make([]xCell, len(head))
	for i, h := range head {
		hdr[i] = xCell{h, stHeader}
	}
	rows = append(rows, hdr)
	raten := map[int]string{} // Zeile → nächste Rate
	a.st.mu.Lock()
	var list []*Rechnung
	for _, x := range a.st.d.Rechnungen {
		if x.Jahr == year && x.Status == statusGueltig {
			list = append(list, x)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return natLess(list[i].Paechter.Mitgliedsnr, list[j].Paechter.Mitgliedsnr) })
	for _, x := range list {
		open := openAmount(x)
		if onlyOpen && open <= 0 {
			continue
		}
		var paid, paidDate any
		if x.BezahltAm != "" {
			paidDate = germanDate(x.BezahltAm)
			paid = paidAmount(x) // tatsächlich gezahlt, nach Gutschriften
		}
		if rate := ratenText(x); rate != "" {
			raten[len(rows)] = rate
		}
		rows = append(rows, []xCell{
			{x.Paechter.Mitgliedsnr, stNormal}, {x.Paechter.Name, stNormal}, {x.Nummer, stNormal}, {x.Result.Gesamt, stNum},
			{germanDate(faelligAm(x)), stNormal}, {paidDate, stNormal}, {paid, stNum}, {open, stNum}, {x.Notiz, stNormal},
		})
	}
	a.st.mu.Unlock()
	breiten := []float64{12, 26, 14, 12, 12, 12, 12, 13, 30}
	if len(raten) > 0 { // nur wenn es Ratenpläne gibt: Worauf bezieht sich »Fällig am«?
		rows[0], breiten = append(rows[0], xCell{"Nächste Rate", stHeader}), append(breiten, 24)
		for i := 1; i < len(rows); i++ {
			rows[i] = append(rows[i], xCell{raten[i], stNormal})
		}
	}
	data, err := writeXLSX("Zahlungen", breiten, rows)
	if err != nil {
		writeErr(w, err)
		return
	}
	name := "Zahlungsuebersicht"
	if onlyOpen {
		name = "Offene_Posten"
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	dateiKopf(w, "attachment", name+"_"+strconv.Itoa(year)+".xlsx")
	_, _ = w.Write(data)
}
