package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"time"
)

// Abgleich zwischen zwei Rechnern (z. B. Kassier und Schriftführer): Jeder Rechner kann eine Abgleich-Datei mit seinen
// Einträgen erzeugen (USB-Stick), der andere liest sie ein. Es werden nur NEUE Einträge übernommen – vorhandene werden
// nie überschrieben oder gelöscht. Vorher gibt es immer eine Vorschau. Belege, Fotos und Barkasse sind nicht dabei.

const abgleichKennung = "kleingarten-abgleich"

type abgleichJahr struct {
	Ausgaben   []Ausgabe           `json:"ausgaben,omitempty"`
	Ablesungen map[string]Ablesung `json:"ablesungen,omitempty"`
}

type abgleichDatei struct {
	Kennung     string                  `json:"kennung"`
	Erstellt    string                  `json:"erstellt"`
	Verein      string                  `json:"verein"`
	Jahre       map[string]abgleichJahr `json:"jahre"`
	Termine     []Termin                `json:"termine,omitempty"`
	Beschluesse []Beschluss             `json:"beschluesse,omitempty"`
	Maengel     []Mangel                `json:"maengel,omitempty"`
	Spenden     []Spende                `json:"spenden,omitempty"`
	Stunden     []EinsatzStunden        `json:"stunden,omitempty"`
}

type abgleichZeile struct {
	Bereich string `json:"bereich"`
	Neu     int    `json:"neu"`
	Da      int    `json:"schonDa"`
}

type abgleichErgebnis struct {
	Zeilen    []abgleichZeile `json:"zeilen"`
	Neu       int             `json:"neu"`
	Angewandt bool            `json:"angewandt"`
	Hinweis   string          `json:"hinweis,omitempty"`
}

func (s *Store) abgleichExportLocked() abgleichDatei {
	d := abgleichDatei{Kennung: abgleichKennung, Erstellt: time.Now().Format(time.RFC3339), Verein: s.d.Settings.VereinName, Jahre: map[string]abgleichJahr{}}
	for k, j := range s.d.Jahre {
		aj := abgleichJahr{Ablesungen: map[string]Ablesung{}}
		for _, a := range j.Ausgaben {
			a.Belege, a.Beleg = nil, ""
			aj.Ausgaben = append(aj.Ausgaben, a)
		}
		for id, a := range j.Ablesungen {
			aj.Ablesungen[id] = a
		}
		d.Jahre[k] = aj
	}
	d.Termine = append(d.Termine, s.d.Termine...)
	d.Beschluesse = append(d.Beschluesse, s.d.Beschluesse...)
	for _, m := range s.d.Maengel {
		m.Foto = ""
		d.Maengel = append(d.Maengel, m)
	}
	d.Spenden = append(d.Spenden, s.d.Spenden...)
	d.Stunden = append(d.Stunden, s.d.Einsatzstunden...)
	return d
}

func ablesungLeer(a Ablesung) bool {
	return a.WasserVJ == nil && a.WasserAkt == nil && a.StromVJ == nil && a.StromAkt == nil && a.Stunden == nil &&
		a.Versicherung == 0 && a.Grundsteuer == 0 && a.Auslagen == 0 && a.Abschlag == 0 && strings.TrimSpace(a.Hinweis) == "" &&
		a.WasserWechsel == nil && a.StromWechsel == nil
}

// ablesungErgaenzen füllt in cur die Felder, die dort fehlen, mit den Werten vom anderen Rechner. Vorhandene
// Werte werden nie überschrieben. Liefert true, wenn mindestens ein Feld dazukam. Nie übernommen werden der
// Vermerk der Schlussrechnung (entsteht nur über den Pächterwechsel) und der Abschlag: Er kommt aus den
// Vorauszahlungen, die nicht zum Abgleich gehören – sonst sänke die Rechnung ohne passende Einnahme in der Kasse.
func ablesungErgaenzen(cur, in Ablesung) (Ablesung, bool) {
	neu := false
	zeiger := func(ziel **float64, quelle *float64) {
		if *ziel == nil && quelle != nil {
			v := *quelle
			*ziel, neu = &v, true
		}
	}
	betrag := func(ziel *float64, quelle float64) {
		if *ziel == 0 && quelle != 0 {
			*ziel, neu = quelle, true
		}
	}
	zeiger(&cur.WasserVJ, in.WasserVJ)
	zeiger(&cur.WasserAkt, in.WasserAkt)
	zeiger(&cur.StromVJ, in.StromVJ)
	zeiger(&cur.StromAkt, in.StromAkt)
	zeiger(&cur.Stunden, in.Stunden)
	betrag(&cur.Versicherung, in.Versicherung)
	betrag(&cur.Grundsteuer, in.Grundsteuer)
	betrag(&cur.Auslagen, in.Auslagen)
	if strings.TrimSpace(cur.Hinweis) == "" && strings.TrimSpace(in.Hinweis) != "" {
		cur.Hinweis, neu = in.Hinweis, true
	}
	if cur.WasserWechsel == nil && in.WasserWechsel != nil {
		w := *in.WasserWechsel
		cur.WasserWechsel, neu = &w, true
	}
	if cur.StromWechsel == nil && in.StromWechsel != nil {
		w := *in.StromWechsel
		cur.StromWechsel, neu = &w, true
	}
	// Ablesedatum: fehlt es hier, kommt es vom anderen Rechner mit (allein zählt es nicht als neue Angabe)
	if cur.Datum == "" && in.Datum != "" {
		cur.Datum = in.Datum
	}
	return cur, neu
}

// abgleichLocked zählt (anwenden=false) oder übernimmt (anwenden=true) die neuen Einträge. Der Aufrufer hält s.mu.
func (s *Store) abgleichLocked(in abgleichDatei, anwenden bool) abgleichErgebnis {
	texteBereinigen(reflect.ValueOf(&in))
	var res abgleichErgebnis
	zeile := func(bereich string, neu, da int) {
		if neu+da > 0 {
			res.Zeilen = append(res.Zeilen, abgleichZeile{bereich, neu, da})
			res.Neu += neu
		}
	}
	aktivePaechterIDs := map[string]bool{}
	for _, p := range s.d.Paechter {
		aktivePaechterIDs[p.ID] = true
	}
	// Was hier gelöscht wurde (Papierkorb), darf über die Datei des anderen Rechners nicht zurückkommen.
	geloescht := s.papierkorbOriginalIDsLocked()
	var err error // Prüfung der übernommenen Einträge wie bei der Eingabe von Hand

	// Ausgaben und Zählerstände je Jahr (nur vorhandene, nicht abgeschlossene Jahre)
	var nAus, dAus, nAb, dAb int
	// stundenVonDort: Jahr|Pächter, deren Gemeinschaftsstunden hier fehlten und vom anderen Rechner kommen. Dort sind
	// die Stunden aus Arbeitseinsätzen schon enthalten; sonst müssen sie hier gebucht werden (siehe Einsatzstunden).
	stundenVonDort := map[string]bool{}
	keys := make([]string, 0, len(in.Jahre))
	for k := range in.Jahre {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		ij := in.Jahre[k]
		mine := s.d.Jahre[k]
		if mine == nil || mine.Abgeschlossen {
			continue
		}
		have := map[string]bool{}
		for _, a := range mine.Ausgaben {
			have[a.ID] = true
		}
		for _, a := range ij.Ausgaben {
			if a.ID == "" || have[a.ID] || geloescht[a.ID] {
				dAus++
				continue
			}
			c, err := cleanAusgabe(a)
			if err != nil {
				continue
			}
			// Prüfhaken und Belege gehören zu diesem Rechner (Belege reisen nicht mit, siehe Export)
			c.ID, c.Geprueft, c.GeprueftAm, c.Belege, c.Beleg = a.ID, false, "", nil, ""
			have[a.ID] = true
			nAus++
			if anwenden {
				mine.Ausgaben = append(mine.Ausgaben, c)
			}
		}
		if mine.Ablesungen == nil && anwenden {
			mine.Ablesungen = map[string]Ablesung{}
		}
		for id, a := range ij.Ablesungen {
			if !aktivePaechterIDs[id] || ablesungLeer(a) {
				continue
			}
			// wie bei der Eingabe von Hand: keine negativen oder unsinnig großen Werte
			if a, err = cleanAblesung(a); err != nil {
				continue
			}
			if mine.Ablesungen[id].Stunden == nil && a.Stunden != nil {
				stundenVonDort[k+"|"+id] = true
			}
			// feldweise ergänzen: was hier fehlt, kommt vom anderen Rechner; was hier steht, bleibt
			erg, neuDazu := ablesungErgaenzen(mine.Ablesungen[id], a)
			if !neuDazu {
				dAb++
				continue
			}
			nAb++
			if anwenden {
				mine.Ablesungen[id] = erg
			}
		}
	}
	zeile("Ausgaben", nAus, dAus)
	zeile("Zählerstände", nAb, dAb)

	// Termine
	haveT := map[string]bool{}
	for _, t := range s.d.Termine {
		haveT[t.ID] = true
	}
	var nT, dT int
	for _, t := range in.Termine {
		if t.ID == "" || haveT[t.ID] || geloescht[t.ID] {
			dT++
			continue
		}
		id := t.ID
		if t, err = cleanTermin(t); err != nil {
			continue // wie bei der Eingabe von Hand: ungültige Einträge kommen nicht herein
		}
		t.ID = id
		nT++
		haveT[t.ID] = true // auch in der Vorschau: Einsatzstunden zu neuen Terminen zählen mit
		if anwenden {
			s.d.Termine = append(s.d.Termine, t)
		}
	}
	if anwenden && nT > 0 {
		sortiereTermine(s.d.Termine)
	}
	zeile("Termine", nT, dT)

	// Beschlüsse (Nummer wird bei Kollision neu vergeben)
	haveB := map[string]bool{}
	for _, b := range s.d.Beschluesse {
		haveB[b.ID] = true
	}
	var nB, dB int
	for _, b := range in.Beschluesse {
		if b.ID == "" || haveB[b.ID] || geloescht[b.ID] {
			dB++
			continue
		}
		if b, err = cleanBeschluss(b); err != nil {
			continue
		}
		nB++
		haveB[b.ID] = true
		if anwenden {
			for _, x := range s.d.Beschluesse {
				if b.Nummer == "" || x.Nummer == b.Nummer {
					b.Nummer = s.beschlussNummerLocked(b)
					break
				}
			}
			if b.Nummer == "" { // erster Beschluss überhaupt
				b.Nummer = s.beschlussNummerLocked(b)
			}
			s.d.Beschluesse = append(s.d.Beschluesse, b)
		}
	}
	zeile("Beschlüsse", nB, dB)

	// Mängel
	haveM := map[string]bool{}
	for _, m := range s.d.Maengel {
		haveM[m.ID] = true
	}
	var nM, dM int
	for _, m := range in.Maengel {
		if m.ID == "" || haveM[m.ID] || geloescht[m.ID] {
			dM++
			continue
		}
		// Mängel einer Person, die es hier nicht (mehr) gibt, z. B. nach Löschung auf Wunsch: nicht übernehmen
		if m.PaechterID != "" && !aktivePaechterIDs[m.PaechterID] {
			continue
		}
		id, pid, stufen := m.ID, m.PaechterID, m.Stufen
		if m, err = cleanMangel(m); err != nil {
			continue
		}
		var gueltig map[string]string // Verlauf der Schreiben vom anderen Rechner bleibt (nur gültige Stufen)
		for st, datum := range stufen {
			if stufeGueltig(st) && gueltigesDatum(datum, false) {
				if gueltig == nil {
					gueltig = map[string]string{}
				}
				gueltig[st] = datum
			}
		}
		m.ID, m.PaechterID, m.Stufen = id, pid, gueltig
		nM++
		haveM[m.ID] = true
		if anwenden {
			m.Foto = ""
			s.d.Maengel = append(s.d.Maengel, m)
		}
	}
	zeile("Mängel", nM, dM)

	// Spenden
	haveS := map[string]bool{}
	for _, x := range s.d.Spenden {
		haveS[x.ID] = true
	}
	var nS, dS int
	for _, x := range in.Spenden {
		if x.ID == "" || haveS[x.ID] {
			dS++
			continue
		}
		if x.Bereinigt { // dort nach Ablauf der Frist ohne Personenbezug: hier käme sie als namenlose offene Spende an
			continue
		}
		// Spenden eines Pächters, der hier nicht (mehr) existiert, z. B. nach Löschung auf Wunsch: nicht übernehmen
		if x.PaechterID != "" && !aktivePaechterIDs[x.PaechterID] {
			continue
		}
		id, pid, bestaetigt := x.ID, x.PaechterID, x.BestaetigtAm
		if x, err = cleanSpende(x); err != nil {
			continue
		}
		if !gueltigesDatum(bestaetigt, true) {
			bestaetigt = ""
		}
		x.ID, x.PaechterID, x.BestaetigtAm, x.Bereinigt = id, pid, bestaetigt, false
		if j := s.d.Jahre[yearKey(x.Jahr)]; j == nil || j.Abgeschlossen {
			x.Jahr = s.d.Settings.Jahr // wie bei der Eingabe von Hand: Kasse des laufenden Jahres
		}
		nS++
		haveS[x.ID] = true
		if anwenden {
			s.d.Spenden = append(s.d.Spenden, x)
		}
	}
	zeile("Spenden", nS, dS)

	// Einsatzstunden (nur zu vorhandenen Terminen und Pächtern, je Termin und Pächter einmal, nur in offene Jahre).
	// Die Stunden werden wie beim Eintragen von Hand auf die Gemeinschaftsstunden gebucht – außer sie kamen eben
	// schon mit den Zählerständen vom anderen Rechner. Sonst nähme ein späteres Ändern des Einsatzes hier Stunden
	// zurück, die nie gebucht wurden.
	haveE := map[string]bool{}
	for _, e := range s.d.Einsatzstunden {
		haveE[e.TerminID+"|"+e.PaechterID] = true
	}
	var nE, dE int
	for _, e := range in.Stunden {
		k := e.TerminID + "|" + e.PaechterID
		if haveE[k] {
			dE++
			continue
		}
		if !haveT[e.TerminID] || !aktivePaechterIDs[e.PaechterID] {
			continue
		}
		if !validNum(e.Stunden) || e.Stunden <= 0 || e.Stunden > maxEinsatzStunden {
			continue
		}
		if e.Jahr == 0 { // Datei ohne Jahr: wie beim Eintragen das aktuelle Abrechnungsjahr
			e.Jahr = s.d.Settings.Jahr
		}
		jahr := s.d.Jahre[yearKey(e.Jahr)]
		if jahr == nil || jahr.Abgeschlossen {
			continue
		}
		e.Stunden = round2(e.Stunden)
		nE++
		haveE[k] = true
		if anwenden {
			s.d.Einsatzstunden = append(s.d.Einsatzstunden, e)
			if !stundenVonDort[yearKey(e.Jahr)+"|"+e.PaechterID] {
				bucheStunden(jahr, e.PaechterID, e.Stunden)
			}
		}
	}
	zeile("Einsatzstunden", nE, dE)

	res.Angewandt = anwenden
	if res.Zeilen == nil {
		res.Zeilen = []abgleichZeile{}
	}
	return res
}

func (a *App) handleAbgleichExport(w http.ResponseWriter, r *http.Request) {
	a.st.mu.Lock()
	d := a.st.abgleichExportLocked()
	a.st.mu.Unlock()
	dateiKopf(w, "attachment", fmt.Sprintf("Abgleich_%s.json", time.Now().Format("2006-01-02")))
	writeJSON(w, 200, d)
}

// handleAbgleichEinlesen: ?anwenden=1 übernimmt, sonst nur Vorschau.
func (a *App) handleAbgleichEinlesen(w http.ResponseWriter, r *http.Request) {
	var in abgleichDatei
	if err := readJSON(w, r, &in); err != nil {
		writeErr(w, err)
		return
	}
	if in.Kennung != abgleichKennung {
		writeErr(w, bad("Das ist keine Abgleich-Datei. Bitte auf dem anderen Rechner »Abgleich-Datei erstellen« benutzen."))
		return
	}
	anwenden := r.URL.Query().Get("anwenden") == "1"
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	res := a.st.abgleichLocked(in, anwenden)
	if anwenden && res.Neu > 0 {
		a.st.audit("Abgleich übernommen: %d neue Einträge", res.Neu) // vor dem Speichern, sonst fehlt er in der Datei
		if err := a.st.saveLocked(); err != nil {
			writeErr(w, err)
			return
		}
	}
	writeJSON(w, 200, res)
}

// papierkorbOriginalIDsLocked nennt die ursprünglichen IDs aller Einträge im Papierkorb. Der Aufrufer hält s.mu.
func (s *Store) papierkorbOriginalIDsLocked() map[string]bool {
	out := map[string]bool{}
	for _, e := range s.d.Papierkorb {
		var x struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(e.Daten, &x) == nil && x.ID != "" {
			out[x.ID] = true
		}
	}
	return out
}
