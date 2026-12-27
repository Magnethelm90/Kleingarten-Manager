package main

import (
	"fmt"
	"time"
)

// Einzug der Jahresrechnung per Lastschrift: Hat ein Pächter ein gültiges Mandat für die Jahresrechnung, bittet die
// Rechnung nicht um eine Überweisung, sondern kündigt den Einzug an (Betrag, Tag, Mandatsreferenz und Gläubiger-ID; das
// ist zugleich die vorgeschriebene Vorabankündigung). Der Hinweis wird beim Ausstellen mit der Rechnung festgeschrieben.

// Einzug sind die Angaben zur Lastschrift, wie sie auf der Rechnung stehen.
type Einzug struct {
	Referenz     string `json:"referenz"`
	GlaeubigerID string `json:"glaeubigerId"`
	Konto        string `json:"konto"`        // nur die letzten vier Stellen der IBAN
	Am           string `json:"am,omitempty"` // JJJJ-MM-TT: Zahlungsziel bzw. nächster Bankarbeitstag; leer = Zahlungsziel schon vorbei
}

// einzugLocked: Einzug für eine Rechnung dieses Pächters mit diesem Zahlungsziel; nil = es wird überwiesen.
// Der Aufrufer hält s.mu.
func (s *Store) einzugLocked(paechterID, zahlungsziel string, heute time.Time) *Einzug {
	if len(s.d.Mandate) == 0 || s.sepaHinweisLocked() != "" {
		return nil
	}
	for _, m := range s.d.Mandate {
		if m.PaechterID != paechterID || !m.Rechnungen || !m.aktiv(heute) || len(m.IBAN) < 4 {
			continue
		}
		e := &Einzug{Referenz: m.Referenz, GlaeubigerID: s.d.Sepa.GlaeubigerID, Konto: m.IBAN[len(m.IBAN)-4:]}
		if d, err := parseDate(zahlungsziel); err == nil {
			if am := naechsterBankarbeitstag(d).Format("2006-01-02"); am > heute.Format("2006-01-02") {
				e.Am = am
			}
		}
		return e
	}
	return nil
}

// rechnungsEinzugLocked: Wird diese offene Rechnung nach heutigem Stand eingezogen? Nicht bei Ratenplan und nicht, wenn
// der Pächter inzwischen um eine Überweisung gebeten wurde (Rücklastschrift, Mahnung). Der Aufrufer hält s.mu.
func (s *Store) rechnungsEinzugLocked(r *Rechnung, heute time.Time) *Einzug {
	if r.Status != statusGueltig || r.Bereinigt || r.Result.Gesamt <= 0 || len(r.Ratenplan) > 0 || openAmount(r) <= 0.005 {
		return nil
	}
	if len(r.Mahnungen) > 0 || s.ruecklastschriftLocked(r.ID) {
		return nil
	}
	return s.einzugLocked(r.PaechterID, r.Settings.Zahlungsziel, heute)
}

// ruecklastschriftLocked: Ist zu dieser Rechnung schon eine Lastschrift zurückgegangen? Der Aufrufer hält s.mu.
func (s *Store) ruecklastschriftLocked(rechnungID string) bool {
	for _, l := range s.d.Lastschriften {
		for _, x := range l.Posten {
			if x.RechnungID == rechnungID && x.Zurueck != "" {
				return true
			}
		}
	}
	return false
}

// ueberweisungErbetenLocked nennt den Grund, warum der Pächter diese Rechnung vielleicht selbst überweist; leer = er
// rechnet mit dem Einzug. Solche Rechnungen kommen nur mit ausdrücklicher Bestätigung in einen Lastschrift-Lauf, sonst
// ginge das Geld womöglich doppelt ein. Der Aufrufer hält s.mu.
func (s *Store) ueberweisungErbetenLocked(r *Rechnung) string {
	switch {
	case s.ruecklastschriftLocked(r.ID):
		return "Die letzte Lastschrift ging zurück"
	case len(r.Mahnungen) > 0:
		return "Die Mahnung bittet um Überweisung"
	case r.Einzug == nil:
		return "Auf der Rechnung steht »bitte überweisen«"
	}
	return ""
}

// satz: »am 15.02.2027 per SEPA-Lastschrift von Ihrem Konto (IBAN endet auf 2051) …«
func (e *Einzug) satz() string {
	wann := "in den nächsten Wochen"
	if e.Am != "" {
		wann = "am " + germanDate(e.Am)
	}
	return fmt.Sprintf("%s per SEPA-Lastschrift von Ihrem Konto (IBAN endet auf %s, Mandatsreferenz %s, Gläubiger-ID %s)", wann, e.Konto, e.Referenz, e.GlaeubigerID)
}

// mitAktuellerAnschriftLocked: Mahnung und Gutschrift entstehen heute und gehen deshalb an die Anschrift aus den Stammdaten; die
// Rechnung selbst bleibt, wie sie ausgestellt wurde. Name und Nummern kommen weiter von der Rechnung (die Forderung
// richtet sich an diese Person). Ist keine Anschrift mehr gespeichert, bleibt die alte. Der Aufrufer hält s.mu.
func (s *Store) mitAktuellerAnschriftLocked(r *Rechnung) Paechter {
	p := r.Paechter
	if r.Bereinigt {
		return p
	}
	for _, x := range s.d.Paechter {
		if x.ID == r.PaechterID && x.Strasse != "" && x.PLZOrt != "" {
			p.Strasse, p.PLZOrt = x.Strasse, x.PLZOrt
		}
	}
	return p
}
