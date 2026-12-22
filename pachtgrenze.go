package main

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

// Pachtobergrenze nach § 5 Abs. 1 Bundeskleingartengesetz: Die Pacht darf höchstens das Vierfache der
// ortsüblichen Pacht im erwerbsmäßigen Obst- und Gemüseanbau betragen (der Wert kommt vom Gutachterausschuss
// oder vom Verband). Das Programm vergleicht den eigenen Pachtsatz je m² damit.

type Pachtgrenze struct {
	ErwerbsobstbauJeQm float64 `json:"erwerbsobstbauJeQm"` // ortsübliche Pacht in €/m² und Jahr
	Quelle             string  `json:"quelle,omitempty"`   // z. B. »Gutachterausschuss 2024«
}

type pachtgrenzeAnsicht struct {
	Pachtgrenze
	PachtJeQm  float64  `json:"pachtJeQm"`
	Hoechst    *float64 `json:"hoechst,omitempty"`    // 4 × ortsübliche Pacht
	Auslastung *float64 `json:"auslastung,omitempty"` // eigener Satz in % der Höchstpacht
	Ueber      bool     `json:"ueber"`
}

func (s *Store) pachtgrenzeLocked() pachtgrenzeAnsicht {
	g := s.d.Pachtgrenze
	a := pachtgrenzeAnsicht{Pachtgrenze: g, PachtJeQm: s.d.Settings.PachtJeQm}
	// Nach dem Runden auf vier Stellen kann ein winziger Eintrag 0 ergeben – dann gibt es keine Grenze zu zeigen
	// (sonst Division durch 0 und eine leere Antwort).
	if h := math.Round(g.ErwerbsobstbauJeQm*4*10000) / 10000; h > 0 {
		p := math.Round(a.PachtJeQm/h*1000) / 10
		a.Hoechst, a.Auslastung = &h, &p
		a.Ueber = a.PachtJeQm > h+0.00005
	}
	return a
}

func (a *App) handlePachtgrenze(w http.ResponseWriter, r *http.Request) {
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	if r.Method == http.MethodPut {
		var in Pachtgrenze
		if err := readJSON(w, r, &in); err != nil {
			writeErr(w, err)
			return
		}
		if !validNum(in.ErwerbsobstbauJeQm) || in.ErwerbsobstbauJeQm > 10 {
			writeErr(w, bad("Bitte die ortsübliche Pacht in Euro je m² und Jahr eintragen (z. B. 0,03)"))
			return
		}
		in.Quelle = trim(in.Quelle, 120)
		a.st.d.Pachtgrenze = in
		a.st.audit("Pachtobergrenze: ortsübliche Pacht %s €/m²", fmtSatz(in.ErwerbsobstbauJeQm))
		a.speichernUndAntworten(w, a.st.pachtgrenzeLocked())
		return
	}
	writeJSON(w, 200, a.st.pachtgrenzeLocked())
}

func (s *Store) pachtgrenzeAufgabenLocked(_ time.Time, add func(stufe, titel, text, ziel, knopf string)) {
	if g := s.pachtgrenzeLocked(); g.Ueber {
		add("warn", "Pacht über der gesetzlichen Höchstgrenze",
			fmt.Sprintf("Der Pachtsatz von %s €/m² liegt über dem Vierfachen der ortsüblichen Pacht (%s €/m², § 5 BKleingG).", fmtSatz(g.PachtJeQm), fmtSatz(*g.Hoechst)),
			"admin:einstellungen:pacht", "Pachtobergrenze")
	}
}

// fmtSatz zeigt Sätze in €/m² mit bis zu 4 Nachkommastellen (0,035 statt gerundet 0,04), ohne unnötige Nullen.
func fmtSatz(x float64) string {
	s := fmtNum(x, 4)
	if strings.Contains(s, ",") {
		s = strings.TrimSuffix(strings.TrimRight(s, "0"), ",")
	}
	return s
}
