package main

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"maps"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
)

// Gartenbegehung und Mängel: Beim Rundgang festgestellte Mängel je Garten mit Frist erfassen, als erledigt
// markieren und dem Pächter eine schriftliche Aufforderung schicken. Die Begehungsliste ist ein Vordruck
// zum Mitnehmen. Nur für den Admin; Mängel gehören zum Pächter des Gartens und werden mit ihm gelöscht.

var mangelArten = []string{"Pflege und Unkraut", "Hecke und Bäume", "Laube und Bauten", "Abfall und Lagerung", "Wege und Zäune", "Wasser und Strom", "Sonstiges"}

// Mangel ist ein bei einer Begehung festgestellter Mangel.
type Mangel struct {
	ID           string `json:"id"`
	Gartennr     string `json:"gartennr"`
	PaechterID   string `json:"paechterId,omitempty"` // Pächter zur Zeit der Feststellung (für Datenschutz und Auskunft)
	Datum        string `json:"datum"`                // Tag der Begehung
	Art          string `json:"art"`
	Beschreibung string `json:"beschreibung"`
	Frist        string `json:"frist,omitempty"`
	ErledigtAm   string `json:"erledigtAm,omitempty"`
	// Stufen: Fahrplan bei verstrichener Frist – Schreiben (erst, erinnerung, zweit) → Datum, an dem es verschickt wurde
	Stufen map[string]string `json:"stufen,omitempty"`
	// Foto: Pfad im Datenordner (maengel_foto.go); FotoBytes nur zum Erzeugen des Schreibens
	Foto      string `json:"foto,omitempty"`
	FotoBytes []byte `json:"-"`
}

// maengelStufen: Reihenfolge der Schreiben. Auf die Aufforderung folgt nach Fristablauf eine Erinnerung, danach
// ein Zweitschreiben mit Hinweis auf die Abmahnung; dann muss der Vorstand über weitere Schritte beraten.
var maengelStufen = []struct{ Key, Titel string }{
	{"erst", "Aufforderung"}, {"erinnerung", "Erinnerung"}, {"zweit", "Zweitschreiben (letzte Frist)"},
}

func stufeGueltig(k string) bool {
	for _, x := range maengelStufen {
		if x.Key == k {
			return true
		}
	}
	return false
}

// kopie liefert einen Mangel, den man nach dem Freigeben der Datensperre noch lesen darf: Stufen ist eine Map, die
// sonst mit dem Original geteilt wäre (gleichzeitiges Lesen und Schreiben einer Map beendet das Programm).
func (m Mangel) kopie() Mangel {
	m.Stufen = maps.Clone(m.Stufen)
	return m
}

// hoechsteStufe: wie weit der Fahrplan bei diesem Mangel ist (-1 = noch kein Schreiben).
func (m Mangel) hoechsteStufe() int {
	h := -1
	for i, x := range maengelStufen {
		if m.Stufen[x.Key] != "" {
			h = i
		}
	}
	return h
}

type mangelAnsicht struct {
	Mangel
	Name string `json:"name"`
}

const maxMaengel = 3000

func cleanMangel(m Mangel) (Mangel, error) {
	m.Gartennr = trim(m.Gartennr, 20)
	m.Beschreibung = trim(strings.Join(strings.Fields(m.Beschreibung), " "), 300)
	if m.Gartennr == "" {
		return m, bad("Bitte die Gartennummer angeben")
	}
	if m.Beschreibung == "" {
		return m, bad("Bitte beschreiben, was zu beseitigen ist, z. B. »Hecke über 1,25 m, bitte auf 1,25 m zurückschneiden«")
	}
	d, err := parseDate(m.Datum)
	if err != nil || d.Year() < 2000 || d.Year() > 2100 {
		return m, bad("Bitte das Datum der Begehung eintragen")
	}
	for _, x := range []string{m.Frist, m.ErledigtAm} {
		if x != "" {
			if f, err := parseDate(x); err != nil || f.Year() < 2000 || f.Year() > 2100 {
				return m, bad("Frist und Erledigt-Datum müssen gültige Daten sein")
			}
		}
	}
	gueltig := false
	for _, a := range mangelArten {
		if a == m.Art {
			gueltig = true
		}
	}
	if !gueltig {
		m.Art = "Sonstiges"
	}
	return m, nil
}

func (a *App) handleMaengelListe(w http.ResponseWriter, r *http.Request) {
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	namen := map[string]string{}
	for _, p := range a.st.d.Paechter {
		namen[p.ID] = p.Name
	}
	out := make([]mangelAnsicht, 0, len(a.st.d.Maengel))
	for _, m := range a.st.d.Maengel {
		n := ""
		if p, ok := a.st.aktiverPaechterLocked(m.Gartennr); ok {
			n = p.Name
		} else if m.PaechterID != "" {
			n = namen[m.PaechterID]
		}
		out = append(out, mangelAnsicht{m, n})
	}
	writeJSON(w, 200, out)
}

func (a *App) handleMangelSpeichern(neu bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in Mangel
		if err := readJSON(w, r, &in); err != nil {
			writeErr(w, err)
			return
		}
		in, err := cleanMangel(in)
		if err != nil {
			writeErr(w, err)
			return
		}
		a.st.mu.Lock()
		defer a.st.mu.Unlock()
		p, ok := a.st.aktiverPaechterLocked(in.Gartennr)
		if neu {
			if !ok {
				writeErr(w, bad(fmt.Sprintf("Für Garten %s ist kein Pächter eingetragen", in.Gartennr)))
				return
			}
			if len(a.st.d.Maengel) >= maxMaengel {
				writeErr(w, bad("Es sind sehr viele Mängel gespeichert. Bitte zuerst erledigte löschen"))
				return
			}
			// Foto und Fahrplan-Schritte nur über die eigenen Endpunkte
			in.ID, in.PaechterID, in.Foto, in.Stufen = newID(), p.ID, "", nil
			a.st.d.Maengel = append(a.st.d.Maengel, in)
			a.st.audit("Mangel festgestellt: Garten %s (%s)", in.Gartennr, in.Art)
		} else {
			id := r.PathValue("id")
			idx := -1
			for i, m := range a.st.d.Maengel {
				if m.ID == id {
					idx = i
				}
			}
			if idx < 0 {
				writeErr(w, notFound("Mangel nicht gefunden"))
				return
			}
			old := a.st.d.Maengel[idx]
			in.ID, in.PaechterID, in.Stufen, in.Foto = id, old.PaechterID, old.Stufen, old.Foto
			if in.Gartennr != old.Gartennr { // anderer Garten: Pächter neu zuordnen
				if !ok {
					writeErr(w, bad(fmt.Sprintf("Für Garten %s ist kein Pächter eingetragen", in.Gartennr)))
					return
				}
				in.PaechterID = p.ID
			}
			a.st.d.Maengel[idx] = in
			if old.ErledigtAm == "" && in.ErledigtAm != "" {
				a.st.audit("Mangel erledigt: Garten %s (%s)", in.Gartennr, in.Art)
			} else {
				a.st.audit("Mangel geändert: Garten %s (%s)", in.Gartennr, in.Art)
			}
		}
		if err := a.st.saveLocked(); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, in)
	}
}

func (a *App) handleMangelLoeschen(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	for i, m := range a.st.d.Maengel {
		if m.ID == id {
			pk := a.st.papierkorbLegeLocked("mangel", "Garten "+m.Gartennr+": "+m.Art, m.PaechterID, m)
			a.st.d.Maengel = append(a.st.d.Maengel[:i], a.st.d.Maengel[i+1:]...)
			a.st.audit("Mangel gelöscht: Garten %s (%s)", m.Gartennr, m.Art)
			if err := a.st.saveLocked(); err != nil {
				writeErr(w, err)
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "papierkorbId": pk})
			return
		}
	}
	writeErr(w, notFound("Mangel nicht gefunden"))
}

// handleMaengelStufe vermerkt, dass ein Schreiben verschickt wurde: Alle offenen Mängel des Gartens bekommen das Datum
// und die neue Frist. Das Cockpit erinnert danach an den nächsten Schritt.
func (a *App) handleMaengelStufe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Gartennr, Stufe, Frist string
	}
	if err := readJSON(w, r, &in); err != nil {
		writeErr(w, err)
		return
	}
	in.Gartennr = strings.TrimSpace(in.Gartennr)
	if !stufeGueltig(in.Stufe) {
		writeErr(w, bad("Unbekannter Schritt"))
		return
	}
	if f, err := parseDate(in.Frist); err != nil || f.Year() < 2000 || f.Year() > 2100 {
		writeErr(w, bad("Bitte die neue Frist eintragen"))
		return
	}
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	n := 0
	heute := time.Now().Format("2006-01-02")
	for i := range a.st.d.Maengel {
		m := &a.st.d.Maengel[i]
		if m.Gartennr == in.Gartennr && m.ErledigtAm == "" {
			stufen := maps.Clone(m.Stufen) // neu bauen: Kopien des Mangels teilen sich sonst die Map
			if stufen == nil {
				stufen = map[string]string{}
			}
			stufen[in.Stufe] = heute
			m.Stufen, m.Frist = stufen, in.Frist
			n++
		}
	}
	if n == 0 {
		writeErr(w, notFound("Für diesen Garten sind keine offenen Mängel eingetragen"))
		return
	}
	a.st.audit("Mängelschreiben verschickt: Garten %s (%s)", in.Gartennr, in.Stufe)
	a.speichernUndAntworten(w, map[string]int{"maengel": n})
}

// maengelFahrplanLocked: Cockpit-Hinweise zu verstrichenen Fristen, je nachdem wie weit der Fahrplan ist.
func (s *Store) maengelFahrplanLocked(heute string, add func(stufe, titel, text, ziel, knopf string)) {
	stand := map[string]int{} // Garten → höchste Stufe der Mängel mit abgelaufener Frist
	for _, m := range s.d.Maengel {
		if m.ErledigtAm == "" && m.Frist != "" && m.Frist < heute {
			if h, ok := stand[m.Gartennr]; !ok || m.hoechsteStufe() > h {
				stand[m.Gartennr] = m.hoechsteStufe()
			}
		}
	}
	var gaerten []string
	for g := range stand {
		gaerten = append(gaerten, g)
	}
	sort.SliceStable(gaerten, func(i, j int) bool { return naturalLess(gaerten[i], gaerten[j]) })
	ersteStufe := 0
	for _, g := range gaerten {
		switch stand[g] {
		case 1:
			add("warn", fmt.Sprintf("Garten %s: Frist nach der Erinnerung verstrichen", g), "Zweitschreiben mit letzter Frist schreiben.", "admin:maengel", "Zweitschreiben")
		case 2:
			add("err", fmt.Sprintf("Garten %s: letzte Frist verstrichen", g), "Die Mängel sind nicht beseitigt. Im Vorstand über Abmahnung und weitere Schritte beraten und das im Beschlussbuch festhalten.", "admin:maengel", "Mängel")
		default:
			ersteStufe++
		}
	}
	if ersteStufe > 0 {
		add("warn", mehrzahl(ersteStufe, "Mängelfrist abgelaufen", "Mängelfristen abgelaufen"), "Nachsehen, ob die Mängel beseitigt sind, oder eine Erinnerung schreiben.", "admin:maengel", "Mängel")
	}
}

// ------------------------------------------------------------------ Begehungsliste (Vordruck)

type begehungZeile struct {
	Garten, Name string
	Offen        []string
	Anbau        string // letzte Schätzung als Hinweis, z. B. »zuletzt 25«
}

func (s *Store) begehungLocked() []begehungZeile {
	letzteNutzung := map[string]*Nutzung{}
	for i := range s.d.Nutzungen {
		n := &s.d.Nutzungen[i]
		if v := letzteNutzung[n.Gartennr]; v == nil || n.Datum >= v.Datum {
			letzteNutzung[n.Gartennr] = n
		}
	}
	var l []begehungZeile
	for _, p := range s.d.Paechter {
		if p.Geloescht || p.AusgeschiedenAm != "" {
			continue
		}
		z := begehungZeile{Garten: p.Gartennr, Name: p.Name}
		if l := letzteNutzung[strings.TrimSpace(p.Gartennr)]; l != nil {
			z.Anbau = "zuletzt " + fmtFlex(l.Anbau)
		}
		for _, m := range s.d.Maengel {
			if m.Gartennr == strings.TrimSpace(p.Gartennr) && m.ErledigtAm == "" {
				z.Offen = append(z.Offen, m.Beschreibung)
			}
		}
		l = append(l, z)
	}
	sort.SliceStable(l, func(i, j int) bool { return naturalLess(l[i].Garten, l[j].Garten) })
	return l
}

func buildBegehungsliste(s Settings, l []begehungZeile) ([]byte, error) {
	if len(l) == 0 {
		return nil, bad("Es sind keine Pächter angelegt")
	}
	pdf := neuesPDF(s, "Begehungsliste", true)
	pdf.AliasNbPages("{nb}")
	mr, mg, mb := markenfarbe(s.Farbe)
	fr, fg, fb := aufgehellt(mr, mg, mb, 0.9)
	const (
		left, right = 10.0, 287.0
		rowH        = 11.0
		bottom      = 190.0
	)
	cols := []struct {
		titel string
		w     float64
	}{{"Garten", 15}, {"Pächter", 46}, {"noch offen aus früheren Begehungen", 78}, {"in Ordnung", 20}, {"Anbau ca. %", 20}, {"Mangel festgestellt (Art, Beschreibung)", 98}}
	var y float64
	seite := func() {
		pdf.AddPage()
		pdf.SetFont("lib", "B", 15)
		pdf.SetTextColor(mr, mg, mb)
		pdf.SetXY(left, 11)
		pdf.CellFormat(right-left, 7, passendKleinStil(pdf, "B", "Begehungsliste – "+s.VereinName, right-left, 15, 9), "", 0, "L", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
		pdf.SetFont("lib", "", 10)
		pdf.SetXY(left, 19)
		pdf.CellFormat(right-left, 6, "Begehung am: ____________________      Begangen von: ______________________________      Eintragen im Programm: Bereich »Mängel«", "", 0, "L", false, 0, "")
		y = 28
		pdf.SetFillColor(fr, fg, fb)
		pdf.SetDrawColor(120, 120, 120)
		pdf.SetLineWidth(0.25)
		pdf.SetFont("lib", "B", 9)
		x := left
		for _, c := range cols {
			pdf.SetXY(x, y)
			pdf.CellFormat(c.w, 7.5, c.titel, "1", 0, "L", true, 0, "")
			x += c.w
		}
		y += 7.5
		pdf.SetFont("lib", "", 7.5)
		pdf.SetTextColor(90, 90, 90)
		pdf.SetXY(left, 199)
		pdf.CellFormat(right-left, 4, passendKlein(pdf, fmt.Sprintf("%s · Begehungsliste · Seite %d von {nb}", s.VereinName, pdf.PageNo()), right-left, 7.5, 5), "", 0, "R", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	}
	seite()
	for _, z := range l {
		if y+rowH > bottom {
			seite()
		}
		offen := trim(strings.Join(z.Offen, "; "), 140)
		x := left
		for i, txt := range []string{z.Garten, z.Name, "", "", "", ""} {
			pdf.SetFont("lib", "", 9.5)
			pdf.SetXY(x, y)
			pdf.CellFormat(cols[i].w, rowH, passendKlein(pdf, txt, cols[i].w-2, 9.5, 6.5), "1", 0, "L", false, 0, "")
			x += cols[i].w
		}
		if offen != "" { // mehrere Zeilen in kleiner Schrift, damit auch längere Texte lesbar bleiben
			pdf.SetFont("lib", "", 8)
			pdf.SetXY(left+cols[0].w+cols[1].w+1, y+1)
			pdf.MultiCell(cols[2].w-2, 3.5, offen, "", "L", false)
		}
		if z.Anbau != "" { // letzte Schätzung klein als Hinweis, darunter ist Platz für die neue
			pdf.SetFont("lib", "", 6.5)
			pdf.SetTextColor(110, 110, 110)
			pdf.SetXY(left+cols[0].w+cols[1].w+cols[2].w+cols[3].w+1, y+0.8)
			pdf.CellFormat(cols[4].w-2, 3, z.Anbau+" %", "", 0, "L", false, 0, "")
			pdf.SetTextColor(0, 0, 0)
		}
		// Kästchen »in Ordnung«
		pdf.SetDrawColor(120, 120, 120)
		pdf.Rect(left+cols[0].w+cols[1].w+cols[2].w+cols[3].w/2-2.5, y+rowH/2-2.5, 5, 5, "D")
		y += rowH
	}
	return pdfBytes(pdf)
}

func (a *App) begehungslistePDF(r *http.Request) ([]byte, string, error) {
	a.st.mu.Lock()
	l := a.st.begehungLocked()
	s := a.st.d.Settings
	a.st.mu.Unlock()
	pdf, err := buildBegehungsliste(s, l)
	return pdf, "Begehungsliste.pdf", err
}

// ------------------------------------------------------------------ Aufforderung an den Pächter

func buildMaengelschreiben(s Settings, p Paechter, ms []Mangel, frist, stufe string) ([]byte, error) {
	if len(ms) == 0 {
		return nil, bad("Für diesen Garten sind keine offenen Mängel eingetragen")
	}
	pdf := neuesPDF(s, "Aufforderung zur Beseitigung von Mängeln – Garten "+p.Gartennr, false)
	mr, mg, mb := markenfarbe(s.Farbe)
	y := briefAnfang(pdf, s, p, time.Now().Format("2006-01-02"))
	pdf.SetFont("lib", "B", 13)
	pdf.SetTextColor(mr, mg, mb)
	pdf.SetXY(leftX, y)
	ueberschrift := "Aufforderung zur Beseitigung von Mängeln"
	switch stufe {
	case "erinnerung":
		ueberschrift = "Erinnerung: Beseitigung von Mängeln"
	case "zweit":
		ueberschrift = "Letzte Aufforderung zur Beseitigung von Mängeln"
	}
	pdf.CellFormat(rightX-leftX, 7, ueberschrift, "", 0, "L", false, 0, "")
	pdf.SetTextColor(0, 0, 0)
	y += 7
	pdf.SetFont("lib", "", 10)
	pdf.SetXY(leftX, y)
	pdf.CellFormat(rightX-leftX, 6, "Garten "+p.Gartennr, "", 0, "L", false, 0, "")
	y += 10
	pdf.SetXY(leftX, y)
	einleitung := "bei der Begehung der Gartenanlage wurden in Ihrem Garten die folgenden Mängel festgestellt:"
	switch stufe {
	case "erinnerung":
		einleitung = "wir hatten Sie aufgefordert, die folgenden Mängel in Ihrem Garten zu beseitigen. Die Frist ist verstrichen, und wir konnten noch keine Beseitigung feststellen:"
	case "zweit":
		einleitung = "trotz unserer Aufforderung und Erinnerung sind die folgenden Mängel in Ihrem Garten nicht beseitigt:"
	}
	y = fliesstext(pdf, y, leftX, rightX-leftX, 5.2, "", 10, s.Brieftexte.text("anrede", nil)+"\n\n"+einleitung, 280, neueSeiteOben(pdf)) + 3
	for i, m := range ms {
		if y > 262 {
			pdf.AddPage()
			y = 20
		}
		pdf.SetFont("lib", "B", 10)
		pdf.SetXY(leftX, y)
		pdf.CellFormat(8, 5.2, fmt.Sprintf("%d.", i+1), "", 0, "L", false, 0, "")
		pdf.SetXY(leftX+8, y)
		pdf.CellFormat(rightX-leftX-8, 5.2, passendKleinStil(pdf, "B", fmt.Sprintf("%s – festgestellt am %s", m.Art, germanDate(m.Datum)), rightX-leftX-8, 10, 7), "", 0, "L", false, 0, "")
		y += 5.4
		y = fliesstext(pdf, y, leftX+8, rightX-leftX-8, 5.2, "", 10, m.Beschreibung, 280, neueSeiteOben(pdf)) + 2.5
		if len(m.FotoBytes) > 0 {
			if cfg, _, err := image.DecodeConfig(bytes.NewReader(m.FotoBytes)); err == nil && cfg.Width > 0 {
				bw := 70.0
				bh := bw * float64(cfg.Height) / float64(cfg.Width)
				if bh > 70 {
					bh = 70
					bw = bh * float64(cfg.Width) / float64(cfg.Height)
				}
				if y+bh > 270 {
					pdf.AddPage()
					y = 20
				}
				name := fmt.Sprintf("mangel%d", i)
				pdf.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: "JPG"}, bytes.NewReader(m.FotoBytes))
				pdf.ImageOptions(name, leftX+8, y, bw, bh, false, fpdf.ImageOptions{ImageType: "JPG"}, 0, "")
				y += bh + 3
			}
		}
	}
	if y > 240 {
		pdf.AddPage()
		y = 20
	}
	y += 2
	pdf.SetFont("lib", "", 10)
	pdf.SetXY(leftX, y)
	key := "maengelErst"
	if stufe == "zweit" {
		key = "maengelZweit"
	}
	text := s.Brieftexte.text(key, map[string]string{"Frist": germanDate(frist)})
	y = fliesstext(pdf, y, leftX, rightX-leftX, 5.2, "", 10, text, 280, neueSeiteOben(pdf)) + 8
	grussUnterschrift(pdf, s, y)
	return pdfBytes(pdf)
}

// briefAnfang beginnt eine neue Seite mit Briefkopf, Absenderzeile, Anschrift des Pächters und Datum
// (Fensterumschlag DIN lang). Liefert die Höhe, ab der der Brieftext beginnt.
func briefAnfang(pdf *fpdf.Fpdf, s Settings, p Paechter, datum string) float64 {
	pdf.AddPage()
	zeichneKopf(pdf, s)
	y := 31.0
	pdf.SetFont("lib", "", 7.5)
	pdf.SetTextColor(60, 60, 60)
	pdf.SetXY(leftX, y)
	pdf.CellFormat(rightX-leftX, rowH, s.Absenderzeile, "", 0, "L", false, 0, "")
	pdf.SetTextColor(0, 0, 0)
	y += 6
	pdf.SetFont("lib", "B", 10)
	pdf.SetXY(leftX, y)
	pdf.CellFormat(rightX-leftX, rowH, p.Versand, "", 0, "R", false, 0, "")
	y += 5
	y += adressZeile(pdf, leftX, y, p.Anrede, "")
	y += adressZeile(pdf, leftX, y, p.Name, "B")
	y += adressZeile(pdf, leftX, y, p.Strasse, "")
	y += adressZeile(pdf, leftX, y, p.PLZOrt, "")
	y += 10
	pdf.SetFont("lib", "", 10)
	pdf.SetXY(leftX, y)
	pdf.CellFormat(rightX-leftX, rowH, "Datum: "+germanDate(datum), "", 0, "R", false, 0, "")
	y += 8
	return y
}

func (a *App) maengelschreibenPDF(r *http.Request) ([]byte, string, error) {
	nr := strings.TrimSpace(r.URL.Query().Get("gartennr"))
	if nr == "" {
		return nil, "", bad("Bitte die Gartennummer angeben")
	}
	a.st.mu.Lock()
	p, ok := a.st.aktiverPaechterLocked(nr)
	var ms []Mangel
	s := a.st.d.Settings
	if ok {
		for _, m := range a.st.d.Maengel {
			if m.ErledigtAm == "" && m.Gartennr == nr {
				m.FotoBytes = a.st.fotoLaden(m)
				ms = append(ms, m.kopie())
			}
		}
	}
	a.st.mu.Unlock()
	if !ok {
		return nil, "", bad(fmt.Sprintf("Für Garten %s ist kein Pächter eingetragen", nr))
	}
	// Frist: gewünschtes Datum, sonst die früheste eingetragene Frist, sonst 14 Tage ab heute
	frist := strings.TrimSpace(r.URL.Query().Get("frist"))
	if _, err := parseDate(frist); err != nil {
		frist = ""
	}
	if frist == "" {
		for _, m := range ms {
			if m.Frist != "" && (frist == "" || m.Frist < frist) {
				frist = m.Frist
			}
		}
	}
	if frist == "" {
		frist = time.Now().AddDate(0, 0, 14).Format("2006-01-02")
	}
	sort.SliceStable(ms, func(i, j int) bool { return ms[i].Datum < ms[j].Datum })
	stufe := r.URL.Query().Get("stufe")
	if !stufeGueltig(stufe) {
		stufe = "erst"
	}
	pdf, err := buildMaengelschreiben(s, p, ms, frist, stufe)
	return pdf, safeName("Maengel_Garten_"+nr, 80) + ".pdf", err
}

// grussUnterschrift setzt Grußformel und Unterschrift (eigene Brieftexte) ab Höhe y.
// Lange eigene Texte brechen um; reicht der Platz nicht, beginnt eine neue Seite.
func grussUnterschrift(pdf *fpdf.Fpdf, s Settings, y float64) {
	gruss, unterschrift := s.Brieftexte.text("gruss", nil), s.Brieftexte.text("unterschrift", nil)
	pdf.SetFont("lib", "", 10)
	zeilen := len(pdf.SplitText(gruss, rightX-leftX)) + len(pdf.SplitText(unterschrift, rightX-leftX))
	if y+float64(zeilen)*6 > 280 { // nicht über den Seitenrand schreiben
		pdf.AddPage()
		y = 20
	}
	y = fliesstext(pdf, y, leftX, rightX-leftX, 6, "", 10, gruss, 280, neueSeiteOben(pdf))
	fliesstext(pdf, y, leftX, rightX-leftX, 6, "", 10, unterschrift, 280, neueSeiteOben(pdf))
}
