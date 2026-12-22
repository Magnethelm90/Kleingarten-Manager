package main

// Prüfhelfer: Kein PDF darf Text außerhalb der Seite setzen. Der Test füllt die Beispieldaten mit den längsten
// erlaubten Texten (über die echten Eingabe-Routen, damit dieselben Grenzen gelten), ruft jede PDF-Route mit allen
// passenden IDs auf und sucht in den unkomprimierten PDFs (siehe pdfPruefer) Textzeilen unterhalb der Seite.
// Lange Freitexte (Beschluss, Protokoll, Rundschreiben) liefen früher unten über den Rand und fehlten im Ausdruck.

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// langerText liefert n Zeichen Fließtext aus normalen Wörtern (ohne Zeilenumbruch).
func langerText(n int) string {
	w := []string{"Der", "Vorstand", "beschließt", "nach", "ausführlicher", "Aussprache", "die", "Instandsetzung", "der",
		"Wasserleitung", "im", "Hauptweg", "einschließlich", "aller", "Nebenarbeiten,", "Kosten", "laut", "Angebot."}
	var b strings.Builder
	for i := 0; b.Len() < n*2; i++ {
		b.WriteString(w[i%len(w)])
		b.WriteByte(' ')
	}
	return string([]rune(b.String())[:n])
}

var tdMuster = regexp.MustCompile(`BT (-?[0-9.]+) (-?[0-9.]+) Td`)
var titelMuster = regexp.MustCompile(`/Title \(([^)]*)\)`)

// textAusserhalb meldet Textzeilen, deren Grundlinie unterhalb der Seite (< 2 mm) oder links außerhalb liegt.
func textAusserhalb(raw []byte) []string {
	var out []string
	for _, m := range tdMuster.FindAllSubmatch(raw, -1) {
		x, _ := strconv.ParseFloat(string(m[1]), 64)
		y, _ := strconv.ParseFloat(string(m[2]), 64)
		if y < 5 || x < 0 {
			out = append(out, fmt.Sprintf("x=%.0f y=%.0f", x, y))
		}
	}
	return out
}

func TestPDFsOhneTextAusserhalbDerSeite(t *testing.T) {
	app, h := newTestApp(t)
	if rec := do(h, "POST", "/api/admin/beispieldaten", map[string]any{}); rec.Code >= 300 {
		t.Fatalf("Beispieldaten: %d %s", rec.Code, rec.Body)
	}
	var mu sync.Mutex
	var funde []string
	aktuell := ""
	// alle PDFs für die wortgenaue Prüfung sammeln (gleiche Dateien nur einmal)
	type gesammelt struct{ route, titel string }
	alle := map[string]gesammelt{}
	pdfPruefer = func(raw []byte) {
		titel := pdfTitel(raw)
		mu.Lock()
		if pdftotextDa() {
			if _, schon := alle[string(raw)]; !schon {
				alle[string(raw)] = gesammelt{aktuell, titel}
			}
		}
		mu.Unlock()
		if f := textAusserhalb(raw); len(f) > 0 {
			titel := pdfTitel(raw)
			mu.Lock()
			funde = append(funde, fmt.Sprintf("%s (%s): %d Zeilen außerhalb, z. B. %s", aktuell, titel, len(f), f[0]))
			mu.Unlock()
		}
	}
	defer func() { pdfPruefer = nil }()

	app.st.mu.Lock()
	jahr := app.st.d.Settings.Jahr
	var pid, gartennr string
	for _, p := range app.st.d.Paechter {
		if !p.Geloescht && p.AusgeschiedenAm == "" && p.Gartennr != "" {
			pid, gartennr = p.ID, p.Gartennr
			break
		}
	}
	var versammlung string
	for _, x := range app.st.d.Termine {
		if x.Art == "Versammlung" {
			versammlung = x.ID
		}
	}
	app.st.mu.Unlock()
	muss := func(methode, pfad string, body any) {
		t.Helper()
		if rec := do(h, methode, pfad, body); rec.Code >= 300 {
			t.Fatalf("%s %s: %d %s", methode, pfad, rec.Code, rec.Body)
		}
	}
	// längste erlaubte Texte über die echten Routen
	muss("POST", "/api/admin/beschluesse", map[string]any{"datum": fmt.Sprintf("%d-03-01", jahr), "gremium": "Vorstand", "titel": langerText(200), "text": langerText(5000)})
	muss("POST", "/api/admin/rundschreiben", map[string]any{"betreff": langerText(150), "text": langerText(12000), "an": "alle"})
	tops := strings.Repeat(langerText(150)+"\n", 20)
	muss("POST", "/api/admin/termine", map[string]any{"datum": fmt.Sprintf("%d-04-01", jahr), "titel": langerText(100), "art": "Versammlung", "von": "18:00", "ort": langerText(100), "notiz": langerText(300), "tops": tops})
	if versammlung != "" {
		var punkte []map[string]any
		for i := 0; i < 8; i++ {
			punkte = append(punkte, map[string]any{"titel": langerText(200), "text": langerText(10000), "beschluss": map[string]any{"titel": langerText(200), "ja": 10}})
		}
		muss("PUT", "/api/admin/termine/"+versammlung+"/protokoll", map[string]any{"gremium": "Mitgliederversammlung", "ort": langerText(120), "leitung": langerText(100), "protokollfuehrer": langerText(100), "punkte": punkte})
	}
	muss("PUT", "/api/admin/vereinsinfo", map[string]any{"ansprechpartner": strings.Repeat(langerText(120)+"\n", 8), "hinweise": strings.Repeat(langerText(200)+"\n", 15)})
	muss("PUT", fmt.Sprintf("/api/admin/kassenpruefung?year=%d", jahr), map[string]any{"pruefer": langerText(200), "feststellungen": langerText(3000), "ergebnis": "mit"})
	var pos []map[string]any
	for i := 0; i < 100; i++ {
		pos = append(pos, map[string]any{"bezeichnung": langerText(120), "kategorie": "Baulichkeiten", "menge": 1, "einheit": "Stück", "einzelwert": 100})
	}
	muss("POST", "/api/admin/wertermittlungen", map[string]any{"gartennr": gartennr, "datum": fmt.Sprintf("%d-05-01", jahr), "anlass": langerText(60), "wertermittler": langerText(100), "bemerkung": langerText(1500), "positionen": pos})
	for i := 0; i < 25; i++ {
		muss("POST", "/api/admin/maengel", map[string]any{"gartennr": gartennr, "art": "Sonstiges", "beschreibung": langerText(300), "datum": fmt.Sprintf("%d-06-01", jahr), "frist": fmt.Sprintf("%d-07-01", jahr)})
	}
	for _, v := range brieftextVorlagen {
		muss("PUT", "/api/admin/brieftexte/"+v.Key, map[string]any{"text": langerText(v.grenze())})
	}
	var fragen []map[string]any
	for i := 0; i < maxFragen; i++ {
		opt := []string{}
		for k := 0; k < maxOptionen; k++ {
			opt = append(opt, langerText(80))
		}
		fragen = append(fragen, map[string]any{"text": langerText(300), "art": "wahl", "optionen": opt, "anmerkung": langerText(1500)})
	}
	muss("POST", "/api/admin/befragungen", map[string]any{"titel": langerText(120), "einleitung": langerText(1500), "fragen": fragen, "rueckgabe": 10})
	muss("PUT", "/api/admin/vertragsbestimmungen", map[string]any{"text": strings.Repeat(langerText(900)+"\n\n", 20)})
	posten := map[string]float64{}
	for i := 0; i < 100; i++ {
		posten[fmt.Sprintf("%03d %s", i, langerText(56))] = 1234.56
	}
	muss("PUT", fmt.Sprintf("/api/admin/haushalt?year=%d", jahr), map[string]any{"einnahmen": posten, "ausgaben": posten, "notiz": langerText(2000)})
	// viele Gärten mit langen Namen und Anschriften (Listen, Bögen, Lageplan)
	for i := 0; i < 150; i++ {
		muss("POST", "/api/admin/paechter", map[string]any{"mitgliedsnr": fmt.Sprintf("9%03d", i), "gartennr": fmt.Sprintf("G%03d", i), "name": langerText(100),
			"strasse": langerText(100), "plzOrt": langerText(100), "gartengroesse": 300, "wasserzaehlerNr": langerText(40), "stromzaehlerNr": langerText(40),
			"email": fmt.Sprintf("p%d@example.org", i), "telefon": langerText(40)})
	}

	// die längste erlaubte Gartennummer, langer Vereinsname (Fuß- und Titelzeilen), beschrifteter Lageplan mit Quelle
	muss("POST", "/api/admin/paechter", map[string]any{"mitgliedsnr": "9999-longnummer", "gartennr": "G" + strings.Repeat("7", 19), "name": langerText(100),
		"strasse": langerText(100), "plzOrt": langerText(100), "gartengroesse": 300, "wasserzaehlerNr": langerText(40), "stromzaehlerNr": langerText(40)})
	app.st.mu.Lock()
	app.st.d.Settings.VereinName = langerText(120)
	app.st.mu.Unlock()
	if rec := doMultipart(h, "/api/admin/lageplan/bild", "plan.jpg", planBildTest(1600, 900)); rec.Code != 200 {
		t.Fatalf("Lageplan-Bild: %d %s", rec.Code, rec.Body)
	}
	var objekte []map[string]any
	for i := 0; i < 5; i++ {
		objekte = append(objekte, map[string]any{"art": "wasserzaehler", "x": 100 + i*350, "y": 700 + i*40, "bez": langerText(60)})
	}
	app.st.mu.Lock()
	karte := map[string]LagePos{}
	for k, v := range app.st.d.Lageplan {
		karte[k] = v
	}
	app.st.mu.Unlock()
	muss("PUT", "/api/admin/lageplan", map[string]any{"positionen": karte, "karte": map[string]any{"massstab": 1, "deckkraft": 0.7, "quelle": langerText(200), "objekte": objekte}})

	// weitere Bereiche mit langen Texten (Kasse, Spenden, Inventar, Ämter, Verträge, Kündigungen …)
	tag := func(md string) string { return fmt.Sprintf("%d-%s", jahr, md) }
	for i := 0; i < 3; i++ {
		muss("POST", "/api/admin/ausgaben", map[string]any{"datum": tag("03-15"), "beschreibung": langerText(300), "kategorie": langerText(80), "betrag": 123456.78})
		muss("POST", "/api/admin/barkasse", map[string]any{"datum": tag("03-16"), "text": langerText(300), "kategorie": langerText(80), "betrag": 99.5})
		muss("POST", "/api/admin/spenden", map[string]any{"datum": tag("04-01"), "jahr": jahr, "betrag": 1234.5, "name": langerText(100), "strasse": langerText(100), "plzOrt": langerText(100), "notiz": langerText(300)})
		muss("POST", "/api/admin/geraete", map[string]any{"name": langerText(120), "inventarnr": langerText(40), "standort": langerText(120), "angeschafft": tag("01-10"), "wert": 999.99, "notiz": langerText(300), "wartungMonate": 6, "letzteWartung": tag("01-10")})
		muss("POST", "/api/admin/schluessel", map[string]any{"nummer": fmt.Sprintf("S-%d-%s", i, langerText(30)), "art": "Tor", "bezeichnung": langerText(120), "pfand": 20, "notiz": langerText(300)})
		muss("POST", "/api/admin/aemter", map[string]any{"amt": langerText(80), "name": langerText(100), "seit": tag("01-01"), "notiz": langerText(300)})
		muss("POST", "/api/admin/bauten", map[string]any{"gartennr": gartennr, "art": "Laube", "flaeche": 24, "baujahr": 1990, "notiz": langerText(300)})
		muss("POST", "/api/admin/vertraege", map[string]any{"art": "Versicherung", "bezeichnung": langerText(120), "partner": langerText(120), "nummer": langerText(60), "beginn": tag("01-01"), "fristMonate": 3, "verlaengert": 12, "kosten": 1234.56, "turnus": "jährlich", "notiz": langerText(300)})
		muss("POST", "/api/admin/wartungsplan", map[string]any{"titel": langerText(120), "ort": langerText(120), "monate": 6, "faellig": tag("02-01")})
	}
	muss("PUT", "/api/admin/spenden/gemeinnuetzigkeit", map[string]any{"anschrift": strings.Repeat(langerText(80)+"\n", 4), "zweck": langerText(200),
		"finanzamt": langerText(80), "steuernummer": langerText(30), "bescheid": "freistellung", "veranlagung": langerText(30),
		"bescheidDatum": time.Now().AddDate(0, 0, -30).Format("2006-01-02")})
	muss("POST", "/api/admin/kuendigungen", map[string]any{"paechterId": pid, "eingang": tag("02-01"), "zum": tag("11-30"), "von": "paechter", "grund": langerText(300), "notiz": langerText(300)})

	// Pächterwechsel mit langen Bemerkungen (Übergabeprotokoll), vor dem Ausstellen der Rechnungen
	app.st.mu.Lock()
	var altID string
	for _, p := range app.st.d.Paechter {
		if !p.Geloescht && p.AusgeschiedenAm == "" && p.Gartennr != "" && p.ID != pid {
			altID = p.ID
			break
		}
	}
	app.st.mu.Unlock()
	null := 0.0
	muss("POST", "/api/admin/paechterwechsel", map[string]any{"altId": altID, "datum": fmt.Sprintf("%d-05-01", jahr), "wasserVJ": null, "stromVJ": null,
		"wasserStand": 99999, "stromStand": 99999, "stunden": 2, "abloese": 1500, "schluessel": langerText(200), "bemerkungen": langerText(1500),
		"neu": map[string]any{"mitgliedsnr": "8001", "name": langerText(100), "strasse": langerText(100), "plzOrt": langerText(100)}})
	muss("POST", "/api/admin/warteliste", map[string]any{"name": langerText(100), "anrede": "Frau", "strasse": langerText(100), "plzOrt": langerText(100),
		"wunsch": langerText(200), "seit": fmt.Sprintf("%d-01-01", jahr), "besichtigungAm": fmt.Sprintf("%d-06-01", jahr), "besichtigungUm": "17:30"})
	muss("PUT", "/api/admin/vorauszahlungen/soll", map[string]any{"paechterId": pid, "betrag": 30})
	muss("POST", "/api/admin/vorauszahlungen", map[string]any{"paechterId": pid, "jahr": jahr, "datum": fmt.Sprintf("%d-02-01", jahr), "betrag": 50})
	// Zählerwechsel und SEPA-Mandate direkt in den Daten (lange Nummern und Namen)
	app.st.mu.Lock()
	app.st.d.Sepa.GlaeubigerID = "DE98ZZZ09999999999"
	if !ibanGueltig(app.st.d.Settings.IBAN) {
		app.st.d.Settings.IBAN = "DE02120300000000202051"
	}
	n := 0
	for _, p := range app.st.d.Paechter {
		if p.Geloescht || p.AusgeschiedenAm != "" || n >= 40 {
			continue
		}
		n++
		alt, neu := 1234.5, 0.0
		ab := app.st.d.Jahre[yearKey(jahr)].Ablesungen[p.ID]
		ab.WasserWechsel = &ZaehlerWechsel{AltEnde: &alt, NeueNr: langerText(40), NeuStart: &neu}
		ab.Hinweis = langerText(300) // steht auf der Rechnung
		app.st.d.Jahre[yearKey(jahr)].Ablesungen[p.ID] = ab
		app.st.d.Mandate = append(app.st.d.Mandate, Mandat{ID: newID(), PaechterID: p.ID, Referenz: fmt.Sprintf("M-%03d", n), Kontoinhaber: langerText(70),
			IBAN: "DE02120300000000202051", Unterschrieben: fmt.Sprintf("%d-01-01", jahr), Monatsbetrag: 20, Rechnungen: n%2 == 0}) // Rechnungen mit Einzug und mit Überweisung
	}
	app.st.mu.Unlock()
	muss("POST", fmt.Sprintf("/api/invoices/issue?year=%d", jahr), map[string]any{"ids": []string{}})
	app.st.mu.Lock()
	var rechnung string
	if len(app.st.d.Rechnungen) > 0 {
		rechnung = app.st.d.Rechnungen[0].ID
	}
	var maengel []string
	for _, m := range app.st.d.Maengel {
		maengel = append(maengel, m.ID)
	}
	app.st.mu.Unlock()
	if rechnung == "" {
		t.Fatal("keine Rechnung ausgestellt")
	}
	muss("POST", "/api/admin/rechnungen/"+rechnung+"/gutschrift", map[string]any{"betrag": 1, "grund": langerText(300), "datum": fmt.Sprintf("%d-08-01", jahr)})

	// IDs aller Einträge sammeln (für {id} in den Routen)
	app.st.mu.Lock()
	ids := map[string]bool{}
	var sammle func(v reflect.Value)
	sammle = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer, reflect.Interface:
			if !v.IsNil() {
				sammle(v.Elem())
			}
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				if !v.Type().Field(i).IsExported() {
					continue
				}
				if f := v.Type().Field(i); f.Name == "ID" && f.Type.Kind() == reflect.String && v.Field(i).String() != "" {
					ids[v.Field(i).String()] = true
				}
				sammle(v.Field(i))
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				sammle(v.Index(i))
			}
		case reflect.Map:
			for _, k := range v.MapKeys() {
				sammle(v.MapIndex(k))
			}
		}
	}
	sammle(reflect.ValueOf(app.st.d))
	var spenden []string
	for _, x := range app.st.d.Spenden {
		if x.BestaetigtAm == "" && x.Strasse != "" {
			spenden = append(spenden, x.ID)
			break
		}
	}
	app.st.mu.Unlock()
	idListe := make([]string, 0, len(ids))
	for id := range ids {
		idListe = append(idListe, id)
	}
	sort.Strings(idListe)

	src, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`HandleFunc\("GET (/api/[^"]+)"`)
	q := url.Values{"year": {fmt.Sprint(jahr)}, "jahr": {fmt.Sprint(jahr)}, "paechter": {pid}, "paechterId": {pid}, "gartennr": {gartennr},
		"ids": {strings.Join(spenden, ",")}, "nr": {gartennr}, "anzahl": {"4"}, "amt": {langerText(60)}, "kandidat": {langerText(100), langerText(100)}}
	geprueft := 0
	ohnePDF := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(string(src), -1) {
		pfad := m[1]
		ohnePDF[pfad] = true
		kandidaten := []string{pfad}
		if strings.Contains(pfad, "{") {
			kandidaten = nil
			for _, id := range idListe {
				kandidaten = append(kandidaten, regexp.MustCompile(`\{[a-zA-Z]+\}`).ReplaceAllString(pfad, url.PathEscape(id)))
			}
		}
		for _, k := range kandidaten {
			for _, art := range []string{"", "fragebogen", "erfassung", "auswertung", "fruehjahr", "herbst", "erst", "zweit", "angebot", "nachfrage", "bestaetigung", "aufnahmeantrag"} {
				qq := url.Values{}
				for a, b := range q {
					qq[a] = b
				}
				if art != "" {
					qq.Set("art", art)
					qq.Set("stufe", art)
				}
				if strings.Contains(pfad, "maengel") {
					qq.Set("ids", strings.Join(maengel, ","))
				}
				aktuell = k + "?art=" + art
				rec := do(h, "GET", k+"?"+qq.Encode(), nil)
				if rec.Code == http.StatusOK && bytes.HasPrefix(rec.Body.Bytes(), []byte("%PDF")) {
					geprueft++
					delete(ohnePDF, pfad)
				}
				if art == "" && !strings.Contains(pfad, "befragung") && !strings.Contains(pfad, "saison") && !strings.Contains(pfad, "maengelschreiben") && !strings.Contains(pfad, "warteliste") {
					break
				}
			}
		}
	}
	// PDFs, die nur per POST entstehen
	aktuell = "POST /api/admin/aushang"
	muss("POST", "/api/admin/aushang", map[string]any{"titel": langerText(80), "text": strings.Repeat(langerText(300)+"\n", 5), "zusatz": langerText(120), "datum": tag("05-01")})
	for _, v := range brieftextVorlagen {
		aktuell = "POST /api/admin/brieftexte/" + v.Key + "/probe"
		muss("POST", "/api/admin/brieftexte/"+v.Key+"/probe", map[string]any{"text": langerText(v.grenze())})
	}
	for p := range ohnePDF {
		if os.Getenv("KM_PDF_LISTE") != "" {
			t.Log("kein PDF:", p)
		}
	}
	if geprueft < 40 {
		t.Errorf("nur %d PDFs erzeugt – erreicht der Test die Routen noch?", geprueft)
	}
	// wortgenau: Text im Rand oder übereinander (parallel, pdftotext braucht je Datei etwas Zeit)
	type auftrag struct {
		raw []byte
		g   gesammelt
	}
	auftraege := make(chan auftrag)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for a := range auftraege {
				f, err := pdfWortFehler(a.raw)
				if err != nil {
					f = []string{"pdftotext: " + err.Error()}
				}
				if len(f) > 0 {
					mu.Lock()
					funde = append(funde, fmt.Sprintf("%s (%s): %d Funde, z. B. %s", a.g.route, a.g.titel, len(f), f[0]))
					mu.Unlock()
				}
			}
		}()
	}
	for raw, g := range alle {
		auftraege <- auftrag{[]byte(raw), g}
	}
	close(auftraege)
	wg.Wait()
	if !pdftotextDa() {
		t.Log("pdftotext fehlt: nur die einfache Prüfung auf Text unterhalb der Seite")
	}
	sort.Strings(funde)
	for _, f := range funde {
		t.Error(f)
	}
}

// Das Übergabeprotokoll schrieb lange Bemerkungen (bis 1500 Zeichen) per MultiCell über den Seitenrand.
func TestUebergabeprotokollLangeTexte(t *testing.T) {
	var roh []byte
	pdfPruefer = func(raw []byte) { roh = raw }
	defer func() { pdfPruefer = nil }()
	for _, anzahl := range []int{0, 1, 3, 6, 10} {
		var m []Mangel
		for i := 0; i < anzahl; i++ {
			m = append(m, Mangel{Art: "Hecke", Beschreibung: langerText(300), Datum: "2026-01-01", Frist: "2026-02-01"})
		}
		u := Uebergabe{Gartennr: "12", Datum: "2026-05-01", AltName: langerText(100), NeuName: "B",
			Bemerkungen: langerText(1500), Schluessel: langerText(200)}
		if _, err := buildUebergabeprotokoll(defaultSettings(), u, m...); err != nil {
			t.Fatal(err)
		}
		if aus := textAusserhalb(roh); len(aus) > 0 {
			t.Errorf("%d Mängel: Text außerhalb der Seite: %v", anzahl, aus)
		}
	}
}

// pdfTitel liest den Titel aus den Metadaten (fpdf schreibt ihn als UTF-16 mit BOM).
func pdfTitel(raw []byte) string {
	m := titelMuster.FindSubmatch(raw)
	if m == nil {
		return ""
	}
	b := m[1]
	if len(b) < 2 || b[0] != 0xFE || b[1] != 0xFF {
		return string(b)
	}
	var r []rune
	for i := 2; i+1 < len(b); i += 2 {
		r = append(r, rune(b[i])<<8|rune(b[i+1]))
	}
	return string(r)
}
