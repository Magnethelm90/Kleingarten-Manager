package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"time"
)

// Papierkorb: Gelöschte Mängel, Termine, Beschlüsse, Verträge und Ausgaben bleiben 30 Tage lang wiederherstellbar. Der Eintrag
// wird unverändert als Abbild abgelegt und beim Wiederherstellen an seinen Platz zurückgestellt. Pächter haben ihren
// eigenen Papierkorb (Geloescht), die Warteliste bleibt bewusst draußen: Dort bedeutet »Löschen« Datenschutz.

const (
	papierkorbTage = 30
	papierkorbMax  = 500
)

// PapierkorbEintrag ist ein gelöschter Eintrag samt Abbild.
type PapierkorbEintrag struct {
	ID          string          `json:"id"`
	Art         string          `json:"art"` // mangel | termin | beschluss | vertrag | ausgabe
	Titel       string          `json:"titel"`
	GeloeschtAm string          `json:"geloeschtAm"` // JJJJ-MM-TT
	PaechterID  string          `json:"paechterId,omitempty"`
	Daten       json.RawMessage `json:"daten"`
}

var papierkorbArten = map[string]string{"mangel": "Mangel", "termin": "Termin", "beschluss": "Beschluss", "vertrag": "Vertrag", "ausgabe": "Ausgabe"}

// papierkorbLegeLocked legt ein Abbild ab. Der Aufrufer hält s.mu und speichert danach.
// Liefert die ID des Eintrags (für »Rückgängig« direkt nach dem Löschen), leer, wenn nichts abgelegt wurde.
func (s *Store) papierkorbLegeLocked(art, titel, paechterID string, v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	id := newID()
	s.d.Papierkorb = append(s.d.Papierkorb, PapierkorbEintrag{ID: id, Art: art, Titel: titel,
		GeloeschtAm: time.Now().Format("2006-01-02"), PaechterID: paechterID, Daten: raw})
	return id // zu viele oder zu alte Einträge räumt papierkorbAufraeumenLocked weg (Dateien erst nach dem Speichern)
}

// papierkorbAufraeumenLocked entfernt, was länger als 30 Tage liegt, dazu die ältesten über papierkorbMax, und speichert. Liefert true, wenn etwas entfernt wurde.
func (s *Store) papierkorbAufraeumenLocked(heute time.Time) bool {
	grenze := heute.AddDate(0, 0, -papierkorbTage).Format("2006-01-02")
	var neu, weg []PapierkorbEintrag
	for i, e := range s.d.Papierkorb {
		if e.GeloeschtAm >= grenze && i >= len(s.d.Papierkorb)-papierkorbMax {
			neu = append(neu, e)
		} else {
			weg = append(weg, e)
		}
	}
	if len(weg) == 0 {
		return false
	}
	s.d.Papierkorb = neu
	// Dateien erst nach erfolgreichem Speichern löschen: scheitert es, kehren die Einträge zurück – ihre Dateien müssen da sein
	if s.saveLocked() == nil {
		s.papierkorbDateienEntfernenLocked(weg)
	}
	return true
}

// papierkorbBeimStart räumt beim Programmstart auf: Die 30 Tage gelten auch, wenn niemand den Papierkorb öffnet.
func (s *Store) papierkorbBeimStart() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.papierkorbAufraeumenLocked(time.Now())
}

// papierkorbDateienEntfernenLocked löscht die Dateien endgültig entfernter Einträge: Belege gelöschter Ausgaben
// und nicht mehr verwendete Mängelfotos. Der Aufrufer hält s.mu und hat die Einträge schon aus dem Papierkorb genommen.
func (s *Store) papierkorbDateienEntfernenLocked(weg []PapierkorbEintrag) {
	fotos := false
	for _, e := range weg {
		switch e.Art {
		case "ausgabe":
			var x ausgabeImPapierkorb
			if json.Unmarshal(e.Daten, &x) == nil {
				for _, b := range x.Belege {
					s.entferneBeleg(b)
				}
			}
		case "mangel":
			fotos = true
		}
	}
	if fotos {
		s.fotosAufraeumenLocked()
	}
}

// papierkorbPersonEntfernen löscht Abbilder, die an der Person hängen (Datenschutz).
func (d *Data) papierkorbPersonEntfernen(id string) bool {
	var neu []PapierkorbEintrag
	changed := false
	for _, e := range d.Papierkorb {
		if e.PaechterID != "" && e.PaechterID == id {
			changed = true
			continue
		}
		if e.Art == "termin" { // Eintragungen der Person bei einem gelöschten Arbeitseinsatz
			var t terminImPapierkorb
			if json.Unmarshal(e.Daten, &t) == nil && slices.ContainsFunc(t.Einsatz, func(x EinsatzStunden) bool { return x.PaechterID == id }) {
				t.Einsatz = slices.DeleteFunc(t.Einsatz, func(x EinsatzStunden) bool { return x.PaechterID == id })
				if raw, err := json.Marshal(t); err == nil {
					e.Daten, changed = raw, true
				}
			}
		}
		neu = append(neu, e)
	}
	if !changed {
		return false
	}
	d.Papierkorb = neu
	return true
}

type papierkorbZeile struct {
	ID          string `json:"id"`
	Art         string `json:"art"`
	ArtText     string `json:"artText"`
	Titel       string `json:"titel"`
	GeloeschtAm string `json:"geloeschtAm"`
	NochTage    int    `json:"nochTage"`
}

func (a *App) handlePapierkorb(w http.ResponseWriter, r *http.Request) {
	a.st.mu.Lock()
	heute := time.Now()
	a.st.papierkorbAufraeumenLocked(heute) // speichert selbst
	out := []papierkorbZeile{}
	for _, e := range a.st.d.Papierkorb {
		rest := papierkorbTage + tageBis(heute, e.GeloeschtAm)
		out = append(out, papierkorbZeile{e.ID, e.Art, papierkorbArten[e.Art], e.Titel, e.GeloeschtAm, max(rest, 0)})
	}
	a.st.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool { return out[i].GeloeschtAm > out[j].GeloeschtAm })
	writeJSON(w, 200, out)
}

func (a *App) handlePapierkorbWiederherstellen(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	d := a.st.d
	for i, e := range d.Papierkorb {
		if e.ID != id {
			continue
		}
		var err error
		switch e.Art {
		case "mangel":
			var m Mangel
			if err = json.Unmarshal(e.Daten, &m); err == nil {
				d.Maengel = append(d.Maengel, m)
			}
		case "termin":
			var t terminImPapierkorb
			if err = json.Unmarshal(e.Daten, &t); err == nil {
				d.Termine = append(d.Termine, t.Termin)
				sortiereTermine(d.Termine)
				da := map[string]bool{}
				for _, x := range d.Einsatzstunden {
					da[x.TerminID+"|"+x.PaechterID] = true
				}
				for _, x := range t.Einsatz { // die Stunden selbst sind nie zurückgenommen worden
					if !da[x.TerminID+"|"+x.PaechterID] {
						d.Einsatzstunden = append(d.Einsatzstunden, x)
					}
				}
			}
		case "beschluss":
			var b Beschluss
			if err = json.Unmarshal(e.Daten, &b); err == nil {
				for _, x := range d.Beschluesse {
					if x.Nummer == b.Nummer {
						b.Nummer = a.st.beschlussNummerLocked(b) // Nummer inzwischen anderweitig vergeben
						break
					}
				}
				d.Beschluesse = append(d.Beschluesse, b)
			}
		case "vertrag":
			var v Vertrag
			if err = json.Unmarshal(e.Daten, &v); err == nil {
				d.Vertraege = append(d.Vertraege, v)
			}
		case "ausgabe":
			var x ausgabeImPapierkorb
			if err = json.Unmarshal(e.Daten, &x); err == nil {
				j := d.Jahre[yearKey(x.Jahr)]
				if j == nil {
					writeErr(w, bad(fmt.Sprintf("Das Abrechnungsjahr %d gibt es nicht mehr", x.Jahr)))
					return
				}
				for _, vorhanden := range j.Ausgaben {
					if vorhanden.ID == x.ID { // z. B. inzwischen über eine Sicherung zurückgekommen
						writeErr(w, bad("Diese Ausgabe ist schon wieder da"))
						return
					}
				}
				j.Ausgaben = append(j.Ausgaben, x.Ausgabe)
			}
		default:
			err = bad("Unbekannte Art")
		}
		if err != nil {
			writeErr(w, bad("Der Eintrag lässt sich nicht wiederherstellen"))
			return
		}
		d.Papierkorb = append(d.Papierkorb[:i], d.Papierkorb[i+1:]...)
		a.st.audit("Aus dem Papierkorb wiederhergestellt: %s %s", papierkorbArten[e.Art], e.Titel)
		a.speichernUndAntworten(w, map[string]bool{"ok": true})
		return
	}
	writeErr(w, notFound("Eintrag nicht im Papierkorb"))
}

func (a *App) handlePapierkorbLeeren(w http.ResponseWriter, r *http.Request) {
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	n := len(a.st.d.Papierkorb)
	weg := a.st.d.Papierkorb
	a.st.d.Papierkorb = nil
	a.st.audit("Papierkorb geleert (%d Einträge)", n)
	if err := a.st.saveLocked(); err != nil {
		writeErr(w, err) // die Einträge sind zurück, also bleiben auch ihre Dateien
		return
	}
	a.st.papierkorbDateienEntfernenLocked(weg) // erst jetzt: sonst zeigten zurückgeholte Einträge ins Leere
	a.st.fotosAufraeumenLocked()
	writeJSON(w, 200, map[string]int{"entfernt": n})
}
