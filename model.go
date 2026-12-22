package main

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Settings enthält alle Preise und Regeln eines Abrechnungsjahres.
type Settings struct {
	VereinName         string `json:"vereinName"`
	Ort                string `json:"ort"`
	Absenderzeile      string `json:"absenderzeile"`
	Jahr               int    `json:"jahr"`
	Rechnungsdatum     string `json:"rechnungsdatum"` // JJJJ-MM-TT
	Zahlungsziel       string `json:"zahlungsziel"`   // JJJJ-MM-TT
	RechnungsnrPraefix string `json:"rechnungsnrPraefix"`
	EinspruchTage      int    `json:"einspruchTage"`
	BankName           string `json:"bankName"`
	IBAN               string `json:"iban"`
	BIC                string `json:"bic"`

	WasserGrundpreis  float64 `json:"wasserGrundpreis"`
	WasserPreis       float64 `json:"wasserPreis"`
	EnergieGrundpreis float64 `json:"energieGrundpreis"`
	EnergiePreis      float64 `json:"energiePreis"`

	Pflichtstunden    float64 `json:"pflichtstunden"`
	StundenObergrenze float64 `json:"stundenObergrenze"`
	VerguetungJeStd   float64 `json:"verguetungJeStd"`
	NachzahlungJeStd  float64 `json:"nachzahlungJeStd"`

	PachtJeQm          float64 `json:"pachtJeQm"`
	VereinsflaecheQm   float64 `json:"vereinsflaecheQm"`
	FreieGaertenQm     float64 `json:"freieGaertenQm"`
	Vereinsbeitrag     float64 `json:"vereinsbeitrag"`
	Territorialverband float64 `json:"territorialverband"`
	UmlageStandard     float64 `json:"umlageStandard"`

	// ZweiteSicherung: optionaler zweiter Ordner (z. B. USB-Stick, Netzlaufwerk),
	// in den Sicherungen zusätzlich gespiegelt werden. Leer = deaktiviert. Der
	// Pfad wird frei vom Vorstand gewählt, es gibt keinen fest einprogrammierten Ort.
	ZweiteSicherung string `json:"zweiteSicherung,omitempty"`

	// Farbe: Vereinsfarbe (#rrggbb) für Programm und Rechnung; leer = Grün.
	Farbe string `json:"farbe,omitempty"`
	// Logo: Dateiname des Vereinslogos im Ordner »Logo« (leer = kein Logo). Wird nur über den eigenen
	// Hochlade-Endpunkt gesetzt; abgeschlossene Jahre und ausgestellte Rechnungen behalten ihr Logo,
	// weil jede neue Datei einen eigenen Namen bekommt und alte nicht gelöscht werden.
	Logo string `json:"logo,omitempty"`
	// Brieftexte: eigene Fassungen der festen Briefsätze (leer = Standard), nur über /api/admin/brieftexte änderbar
	Brieftexte Brieftexte `json:"brieftexte"`
}

// GartenEintrag ist ein Abschnitt in der Belegungshistorie eines Gartens:
// welcher Pächter hatte ihn von wann bis wann (Bis leer = bis heute). Bleibt
// auch nach einer endgültigen Löschung des Pächters erhalten, damit z. B.
// Rückfragen zu alten Zählerständen eines früheren Pächters beantwortbar sind.
type GartenEintrag struct {
	Gartennr    string `json:"gartennr"`
	PaechterID  string `json:"paechterId"`
	Mitgliedsnr string `json:"mitgliedsnr"`
	Name        string `json:"name"`
	Seit        string `json:"seit"`          // JJJJ-MM-TT
	Bis         string `json:"bis,omitempty"` // leer = aktuell
	// Vergeben: Abschnitt entstand durch eine echte Vergabe (Pächterwechsel oder von der Warteliste), nicht
	// durch das erstmalige Eintragen eines langjährigen Pächters ins Programm (für die Jahresmeldung).
	Vergeben bool `json:"vergeben,omitempty"`
}

// Paechter sind die Stammdaten eines Pächters (ändern sich selten).
type Paechter struct {
	ID          string `json:"id"`
	Mitgliedsnr string `json:"mitgliedsnr"`
	Gartennr    string `json:"gartennr"`
	Anrede      string `json:"anrede"`
	Name        string `json:"name"`
	Strasse     string `json:"strasse"`
	PLZOrt      string `json:"plzOrt"`
	Versand     string `json:"versand"`
	// Email und Telefon: Kontakt für Rückfragen; die E-Mail-Adresse wird beim
	// Vorbereiten der Rechnungs-E-Mail als Empfänger eingesetzt.
	Email            string   `json:"email,omitempty"`
	Telefon          string   `json:"telefon,omitempty"`
	Gartengroesse    float64  `json:"gartengroesse"`
	UmlageAbweichend *float64 `json:"umlageAbweichend"`
	WasserzaehlerNr  string   `json:"wasserzaehlerNr"`
	StromzaehlerNr   string   `json:"stromzaehlerNr"`
	// OhneStrom: Garten hat keinen Stromanschluss – kein Strom auf der Rechnung, auch kein Grundpreis.
	OhneStrom bool `json:"ohneStrom,omitempty"`
	// Eichjahr der Zähler (0 = unbekannt), für die Eichfristen (siehe eichung.go). Wird nur über die
	// Eichfristen-Liste oder automatisch beim Zählerwechsel gesetzt.
	WasserEichjahr int `json:"wasserEichjahr,omitempty"`
	StromEichjahr  int `json:"stromEichjahr,omitempty"`
	// Notiz: interner Vermerk, erscheint nirgends auf der Rechnung.
	Notiz string `json:"notiz,omitempty"`

	// Geloescht: Papierkorb statt endgültigem Löschen. Ein gelöschter Pächter
	// verschwindet aus allen aktiven Ansichten und Berechnungen, seine
	// Zählerstände und Rechnungen bleiben aber erhalten und lassen sich
	// wiederherstellen.
	Geloescht   bool   `json:"geloescht,omitempty"`
	GeloeschtAm string `json:"geloeschtAm,omitempty"` // JJJJ-MM-TT

	// AusgeschiedenAm: Garten beim Pächterwechsel an diesem Tag (JJJJ-MM-TT) übergeben. Der Pächter bleibt
	// bis zum Jahreswechsel für seine Schlussrechnung im laufenden Jahr und kommt dann in den Papierkorb.
	AusgeschiedenAm string `json:"ausgeschiedenAm,omitempty"`
}

// Ablesung sind die jährlichen Eingaben pro Pächter.
type Ablesung struct {
	WasserVJ     *float64 `json:"wasserVJ"`
	WasserAkt    *float64 `json:"wasserAkt"`
	StromVJ      *float64 `json:"stromVJ"`
	StromAkt     *float64 `json:"stromAkt"`
	Stunden      *float64 `json:"stunden"`
	Versicherung float64  `json:"versicherung"`
	Grundsteuer  float64  `json:"grundsteuer"`
	Auslagen     float64  `json:"auslagen"`
	Abschlag     float64  `json:"abschlag"`
	Hinweis      string   `json:"hinweis"`
	// Datum: an diesem Tag wurde abgelesen (JJJJ-MM-TT). Setzt das Programm beim ersten aktuellen Stand selbst,
	// lässt sich von Hand ändern; spätere Korrekturen der Stände ändern es nicht.
	Datum string `json:"datum,omitempty"`

	// Wurde der Zähler unterjährig getauscht, wird der Verbrauch aus dem Endstand
	// des alten und dem Anfangsstand des neuen Zählers zusammengerechnet, statt
	// einfach Akt. minus VJ zu bilden. WasserAkt/StromAkt ist dann der aktuelle
	// Stand des NEUEN Zählers.
	WasserWechsel *ZaehlerWechsel `json:"wasserWechsel,omitempty"`
	StromWechsel  *ZaehlerWechsel `json:"stromWechsel,omitempty"`

	// Schluss: Schlussrechnung wegen Pächterwechsel am angegebenen Tag (JJJJ-MM-TT). Abgerechnet wird nur der
	// Verbrauch bis zur Übergabe, die Beiträge für das Folgejahr entfallen (die zahlt der neue Pächter).
	Schluss string `json:"schluss,omitempty"`
}

// ZaehlerWechsel dokumentiert einen unterjährigen Zählertausch.
type ZaehlerWechsel struct {
	AltEnde  *float64 `json:"altEnde"`  // Endstand des alten Zählers
	NeueNr   string   `json:"neueNr"`   // Nummer des neuen Zählers
	NeuStart *float64 `json:"neuStart"` // Anfangsstand des neuen Zählers
}

// Jahr fasst die Daten eines Abrechnungsjahres zusammen. Abgeschlossene Jahre
// enthalten eine Kopie der Einstellungen und Pächter, damit alte Rechnungen
// später unverändert neu gedruckt werden können.
type Jahr struct {
	Abgeschlossen bool                `json:"abgeschlossen"`
	Settings      *Settings           `json:"settings,omitempty"`
	Paechter      []Paechter          `json:"paechter,omitempty"`
	Ablesungen    map[string]Ablesung `json:"ablesungen"`
	// Versorger: Hauptzähler und Versorgerrechnung, nur für den Kassenbericht
	Versorger *Versorger `json:"versorger,omitempty"`
	// Ausgaben: sonstige Buchungen der Vereinskasse (Kontoführung, Anschaffungen, ...)
	Ausgaben []Ausgabe `json:"ausgaben,omitempty"`
	// Anfangsbestand der Vereinskasse zu Jahresbeginn, für den Kassenbericht.
	// Wird beim Jahreswechsel automatisch aus dem Kassenbestand des Vorjahres
	// vorbelegt, kann aber jederzeit von Hand angepasst werden.
	Anfangsbestand *float64 `json:"anfangsbestand,omitempty"`
	// AnfangAutomatisch: der Anfangsbestand stammt aus dem Jahreswechsel und folgt dem Endbestand des Vorjahres,
	// wenn dort nachgebucht wird. Von Hand geändert = false (dann warnt nur das Cockpit bei Abweichung).
	AnfangAutomatisch bool `json:"anfangAutomatisch,omitempty"`
	// Barkasse: Kassenbuch für Bargeld (siehe barkasse.go); BarAnfang leer = Endbestand des Vorjahres
	Barkasse    []Barbuchung `json:"barkasse,omitempty"`
	BarAnfang   *float64     `json:"barAnfang,omitempty"`
	BarLetzteNr int          `json:"barLetzteNr,omitempty"` // zuletzt vergebene Belegnummer (wird nie neu vergeben)
}

// AdminAuth speichert ein Passwort nur als Hash (für Admin und Kassenprüfer).
type AdminAuth struct {
	Salt string `json:"salt,omitempty"`
	Hash string `json:"hash,omitempty"`
	Iter int    `json:"iter,omitempty"`
}

// AuditEntry ist ein Eintrag im Änderungsprotokoll. Da es nur ein gemeinsames
// Admin-Passwort gibt (keine einzelnen Benutzerkonten), wird nicht festgehalten
// wer etwas geändert hat, nur wann und was.
type AuditEntry struct {
	Zeit   string `json:"zeit"` // RFC3339
	Aktion string `json:"aktion"`
}

// Data ist der komplette Datenbestand (eine JSON-Datei).
type Data struct {
	Version  int              `json:"version"`
	Settings Settings         `json:"settings"`
	Paechter []Paechter       `json:"paechter"`
	Jahre    map[string]*Jahr `json:"jahre"`
	Admin    AdminAuth        `json:"admin"`
	// PruefAuth: eigenes, optionales Passwort für einen Kassenprüfer-Zugang mit
	// Lesezugriff auf den Kassenbericht (inkl. Geprüft-Haken und Kassenprüfung), aber ohne die
	// übrigen Admin-Rechte. Leer = Rolle nicht eingerichtet.
	PruefAuth AdminAuth `json:"pruefAuth,omitempty"`
	// Rechnungen ist das Archiv aller ausgestellten Rechnungen. Jeder Eintrag
	// enthält eine vollständige Kopie der damaligen Werte.
	Rechnungen []*Rechnung `json:"rechnungen"`
	// AuditLog: Änderungsprotokoll (Pächter, Preise, Jahreswechsel, ...), auf die
	// letzten maxAuditLog (5000) Einträge begrenzt.
	AuditLog []AuditEntry `json:"auditLog,omitempty"`
	// GartenHistorie: Belegungshistorie je Garten (unabhängig vom Abrechnungsjahr).
	GartenHistorie []GartenEintrag `json:"gartenHistorie,omitempty"`
	// TutorialGesehen: der Einführungsrundgang wurde durchlaufen oder übersprungen
	// und erscheint nicht mehr automatisch (über die Hilfe jederzeit abrufbar).
	TutorialGesehen bool `json:"tutorialGesehen,omitempty"`
	// EinrichtungFertig: der Einrichtungs-Assistent wurde einmal bis zum Speichern durchlaufen;
	// danach bietet die Übersicht ihn nicht mehr an (in den Einstellungen bleibt er erreichbar).
	EinrichtungFertig bool `json:"einrichtungFertig,omitempty"`
	// Demo: der Datenbestand besteht aus Beispieldaten (erfundener Verein zum Ausprobieren).
	Demo bool `json:"demo,omitempty"`
	// Lageplan: Position jedes Gartens (Schlüssel Gartennummer) auf der Karte im Lageplan, in Bildpunkten.
	// Leer = Gärten erscheinen als Raster, nach Gartennummer sortiert.
	Lageplan map[string]LagePos `json:"lageplan,omitempty"`
	// LageKarte: Hintergrundbild (eigener Plan), Leitungen und Einrichtungen (siehe lagekarte.go)
	LageKarte LageKarte `json:"lageKarte"`
	// Warteliste: Interessenten für einen Garten, in der Reihenfolge ihrer Anmeldung.
	Warteliste []Bewerber `json:"warteliste,omitempty"`
	// Termine: Jahresplaner des Vereins (Arbeitseinsätze, Versammlungen, Ablesung, ...).
	Termine []Termin `json:"termine,omitempty"`
	Maengel []Mangel `json:"maengel,omitempty"`
	// Einsatzstunden: wer bei welchem Arbeitseinsatz wie viele Stunden geleistet hat (siehe einsatz.go)
	Einsatzstunden []EinsatzStunden `json:"einsatzstunden,omitempty"`
	// KontoFingerprints: gekürzte Hashes bereits übernommener Kontobuchungen (kein Klartext), gegen doppeltes Buchen
	KontoFingerprints []string `json:"kontoFingerprints,omitempty"`
	// KontoGelernt: Prüfsumme des Absendernamens laut Bank → Pächter-ID (kontolernen.go), kein Klartext
	KontoGelernt map[string]string `json:"kontoGelernt,omitempty"`
	// Spenden und Angaben zur Gemeinnützigkeit für Zuwendungsbestätigungen (siehe spenden.go)
	Spenden           []Spende          `json:"spenden,omitempty"`
	Gemeinnuetzigkeit Gemeinnuetzigkeit `json:"gemeinnuetzigkeit"`
	// Vereinsinfo: Ansprechpartner und Hinweise für Willkommensmappe, Exposé und Amtsübergabe
	Vereinsinfo Vereinsinfo `json:"vereinsinfo"`
	// Nutzungen: geschätzte Flächenanteile bei Begehungen (Drittelregelung, siehe nutzung.go)
	Nutzungen []Nutzung `json:"nutzungen,omitempty"`
	// SEPA-Lastschrift: Einstellungen, Mandate und Läufe (siehe sepa.go)
	Sepa          SepaEinstellungen `json:"sepa"`
	Mandate       []Mandat          `json:"mandate,omitempty"`
	Lastschriften []LastschriftLauf `json:"lastschriften,omitempty"`
	// Vorauszahlungen per Überweisung: Monatsbetrag je Pächter und eingegangene Zahlungen (siehe vorauszahlung.go)
	VorauszahlungSoll map[string]float64 `json:"vorauszahlungSoll,omitempty"`
	Vorauszahlungen   []Vorauszahlung    `json:"vorauszahlungen,omitempty"`
	// Rundschreiben des Vorstands (siehe rundschreiben.go), Schlüssel und Geräte des Vereins (siehe inventar.go)
	Rundschreiben []Rundschreiben `json:"rundschreiben,omitempty"`
	Schluessel    []Schluessel    `json:"schluessel,omitempty"`
	Geraete       []Geraet        `json:"geraete,omitempty"`
	// Wartungsplan für Gemeinschaftsflächen (wartungsplan.go) und Geburtstage mit Einwilligung (geburtstag.go)
	Wartungsplan []Wartungsaufgabe     `json:"wartungsplan,omitempty"`
	Geburtstage  map[string]Geburtstag `json:"geburtstage,omitempty"`
	// Vertragsbestimmungen für den Pachtvertrag (leer = Standardtext, siehe pachtvertrag.go)
	Vertragsbestimmungen string `json:"vertragsbestimmungen,omitempty"`
	// Beschlussbuch, Verträge des Vereins und Haushaltspläne je Jahr (siehe verwaltung.go)
	Beschluesse []Beschluss              `json:"beschluesse,omitempty"`
	Vertraege   []Vertrag                `json:"vertraege,omitempty"`
	Haushalt    map[string]Haushaltsplan `json:"haushalt,omitempty"`
	// Mitgliederbefragungen mit anonymen Strichlisten-Summen (siehe befragung.go)
	Befragungen []Befragung `json:"befragungen,omitempty"`
	// Kündigungen mit Fahrplan bis zur Übergabe (siehe kuendigung.go)
	KuendigungsRegel KuendigungsRegel `json:"kuendigungsRegel"`
	Satzungsfristen  Satzungsfristen  `json:"satzungsfristen"`
	Kuendigungen     []Kuendigung     `json:"kuendigungen,omitempty"`
	// Eichfristen der Zähler (siehe eichung.go), Kassenprüfungen je Jahr (siehe pruefung.go),
	// Ämter des Vereins (siehe aemter.go) und die Pachtobergrenze nach § 5 BKleingG (siehe pachtgrenze.go)
	Eichfristen      Eichfristen               `json:"eichfristen"`
	Kassenpruefungen map[string]Kassenpruefung `json:"kassenpruefungen,omitempty"`
	Aemter           []Amt                     `json:"aemter,omitempty"`
	Pachtgrenze      Pachtgrenze               `json:"pachtgrenze"`
	// Bauwerke je Garten (Laubenkataster, siehe bauten.go) und Protokolle von Versammlungen (siehe sitzung.go)
	Bauwerke  []Bauwerk                    `json:"bauwerke,omitempty"`
	Sitzungen map[string]Sitzungsprotokoll `json:"sitzungen,omitempty"`
	// Uebergaben: durchgeführte Pächterwechsel, für das Übergabeprotokoll.
	Uebergaben []Uebergabe `json:"uebergaben,omitempty"`

	// AllesGeschuetzt: mit Admin-Passwort ist ohne Anmeldung gar nichts sichtbar (auch keine Zählerstände und
	// Rechnungen) – für Rechner, die mehrere Personen nutzen. Siehe vollschutz in api.go.
	AllesGeschuetzt bool `json:"allesGeschuetzt,omitempty"`

	// Papierkorb: gelöschte Einträge, 30 Tage wiederherstellbar (papierkorb.go).
	// KassenVorlagen: Vorlagen für wiederkehrende Ausgaben im Kassenbuch (kassenvorlagen.go)
	KassenVorlagen []KassenVorlage `json:"kassenVorlagen,omitempty"`

	Papierkorb []PapierkorbEintrag `json:"papierkorb,omitempty"`
	// Zurueckgestellt: Cockpit-Hinweise, die bis zu einem Datum ausgeblendet sind (Schlüssel = Hash, aufgaben.go).
	Zurueckgestellt map[string]string `json:"zurueckgestellt,omitempty"`
	// Probe: Ergebnis der letzten Wiederherstellungs-Probe (wiederherstellung.go).
	Probe *Wiederherstellungsprobe `json:"probe,omitempty"`
	// LetzteVersion/Selbsttest: Selbsttest beim ersten Start nach einem Update (selbsttest.go)
	LetzteVersion string      `json:"letzteVersion,omitempty"`
	Selbsttest    *Selbsttest `json:"selbsttest,omitempty"`
	// EinstellungsVerlauf: letzte Stände der Preise und Einstellungen zum Zurücknehmen (einstellungsverlauf.go)
	EinstellungsVerlauf []EinstellungsStand `json:"einstellungsVerlauf,omitempty"`

	// AusModule: ausgeblendete Bereiche (module.go); leer = alles sichtbar.
	AusModule []string `json:"ausModule,omitempty"`

	// Vereinsjahr: von Hand abgehakte Punkte im Vereinsjahr (vereinsjahr.go), je Kalenderjahr.
	Vereinsjahr map[string][]string `json:"vereinsjahr,omitempty"`
	// Dokumente und Wertermittlungen der Gartenakte (je Garten).
	Dokumente        []GartenDokument `json:"dokumente,omitempty"`
	Wertermittlungen []Wertermittlung `json:"wertermittlungen,omitempty"`
}

// LagePos ist die Position eines Gartens im Lageplan (linke obere Ecke der Kachel). Mit Umriss ist der Garten
// eine Fläche auf der Karte; X/Y ist dann die linke obere Ecke des Umrisses.
type LagePos struct {
	X      int     `json:"x"`
	Y      int     `json:"y"`
	Umriss []Punkt `json:"umriss,omitempty"`
}

func defaultSettings() Settings {
	return Settings{
		VereinName:         "Kleingartenverein Mustername e. V.",
		Ort:                "12345 Musterstadt",
		Absenderzeile:      "Kleingartenverein Mustername e.V. – Vorname Nachname – Kassenwart – kasse@example.org",
		Jahr:               2025,
		Rechnungsdatum:     "2026-01-10",
		Zahlungsziel:       "2026-02-15",
		RechnungsnrPraefix: "100",
		EinspruchTage:      10,
		BankName:           "Musterbank",
		IBAN:               "DE00 0000 0000 0000 0000 00",
		BIC:                "MUSTDEXXXXX",
		WasserGrundpreis:   1.70,
		WasserPreis:        2.04,
		EnergieGrundpreis:  3.20,
		EnergiePreis:       0.42,
		Pflichtstunden:     12,
		StundenObergrenze:  24,
		VerguetungJeStd:    5,
		NachzahlungJeStd:   10,
		PachtJeQm:          0.07,
		VereinsflaecheQm:   55.4,
		FreieGaertenQm:     223,
		Vereinsbeitrag:     51,
		Territorialverband: 21,
		UmlageStandard:     35,
	}
}

func newData() *Data {
	s := defaultSettings()
	return &Data{
		Version:   datenVersion,
		Settings:  s,
		Paechter:  []Paechter{},
		Jahre:     map[string]*Jahr{yearKey(s.Jahr): {Ablesungen: map[string]Ablesung{}}},
		AusModule: slices.Clone(standardAusModule),
	}
}

func yearKey(y int) string { return fmt.Sprintf("%d", y) }

// ---- Hilfsfunktionen ----

// round2 rundet kaufmännisch auf 2 Nachkommastellen (wie ROUND in Excel).
func round2(x float64) float64 {
	if x >= 0 {
		return math.Round(x*100+1e-9) / 100
	}
	return math.Round(x*100-1e-9) / 100
}

func validNum(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0) && x >= 0 && x < 1e9
}

func validNumPtr(p *float64) bool { return p == nil || validNum(*p) }

func trim(s string, max int) string {
	s = strings.TrimSpace(nurDruckbar(s))
	r := []rune(s)
	if len(r) > max {
		r = r[:max]
	}
	return string(r)
}

// emailGueltig prüft eine E-Mail-Adresse grob (ein @, Domain mit Punkt, keine Leer- oder
// Sonderzeichen). Bewusst streng bei Zeichen wie ? & # %, die in einem mailto-Link stören würden;
// echte Vereinsadressen enthalten sie praktisch nie.
func emailGueltig(s string) bool {
	if len(s) > 100 || strings.ContainsAny(s, " \t\r\n\"(),:;<>[]\\?&#%") {
		return false
	}
	for _, r := range s {
		if r < 0x21 || r == 0x7f {
			return false
		}
	}
	lokal, domain, ok := strings.Cut(s, "@")
	if !ok || lokal == "" || strings.Contains(domain, "@") {
		return false
	}
	return strings.Contains(domain, ".") && !strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".") && !strings.Contains(domain, "..")
}

func parseDate(s string) (time.Time, error) { return time.Parse("2006-01-02", s) }

func germanDate(s string) string {
	t, err := parseDate(s)
	if err != nil {
		return s
	}
	return t.Format("02.01.2006")
}

// fmtNum formatiert Zahlen deutsch (Komma als Dezimaltrenner, Punkt als Tausender).
func fmtNum(x float64, decimals int) string {
	if x == 0 {
		x = 0 // Minus-Null (-0) wie 0 behandeln
	}
	neg := x < 0
	if neg {
		x = -x
	}
	s := fmt.Sprintf("%.*f", decimals, x)
	intPart, frac := s, ""
	if i := strings.Index(s, "."); i >= 0 {
		intPart, frac = s[:i], s[i+1:]
	}
	var b strings.Builder
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	out := b.String()
	if decimals > 0 {
		out += "," + frac
	}
	if neg && strings.Trim(out, "0.,") != "" { // »-0,00« nur, wenn wirklich etwas übrig bleibt
		out = "-" + out
	}
	return out
}

func fmtEUR(x float64) string { return fmtNum(x, 2) + " €" }

// fmtPreis zeigt einen Einzelpreis (je kWh, m³, m², Stunde) mit 2 bis 4 Nachkommastellen: 0,3456 € statt gerundet
// 0,35 € – sonst passte der gedruckte Preis nicht zum berechneten Betrag.
func fmtPreis(x float64) string {
	s := fmtNum(x, 4)
	for strings.HasSuffix(s, "0") && len(s)-strings.Index(s, ",") > 3 {
		s = s[:len(s)-1]
	}
	return s + " €"
}

// fmtFlex zeigt Zahlen mit bis zu 2 Nachkommastellen ohne unnötige Nullen.
func fmtFlex(x float64) string {
	s := fmtNum(x, 2)
	if strings.Contains(s, ",") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimSuffix(s, ",")
	}
	return s
}

// nurDruckbar entfernt Zeichen jenseits von U+FFFF (z. B. Emoji): Die PDF-Bibliothek kann sie nicht setzen und
// bricht sonst beim Erzeugen jeder Rechnung oder Liste ab, in der der Text vorkommt.
func nurDruckbar(s string) string {
	if !utf8.ValidString(s) {
		// kaputte Bytefolgen (z. B. aus einer Datei in anderer Kodierung) bringen die PDF-Bibliothek zum Absturz
		s = strings.ToValidUTF8(s, "")
	}
	for _, r := range s {
		if r > 0xFFFF {
			return strings.Map(func(r rune) rune {
				if r > 0xFFFF {
					return -1
				}
				return r
			}, s)
		}
	}
	return s
}

// texteBereinigen wendet nurDruckbar auf alle Texte im Datenbestand an (beim Laden und vor jedem Speichern), damit
// auch alte Daten, eingespielte Sicherungen und Felder ohne eigene Prüfung nie ein PDF zum Absturz bringen.
func texteBereinigen(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			texteBereinigen(v.Elem())
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				texteBereinigen(v.Field(i))
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			texteBereinigen(v.Index(i))
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			wert := reflect.New(v.Type().Elem()).Elem()
			wert.Set(v.MapIndex(k))
			texteBereinigen(wert)
			neu := k
			if k.Kind() == reflect.String {
				if b := nurDruckbar(k.String()); b != k.String() {
					neu = reflect.ValueOf(b).Convert(k.Type())
					v.SetMapIndex(k, reflect.Value{})
				}
			}
			v.SetMapIndex(neu, wert)
		}
	case reflect.String:
		if v.CanSet() {
			if b := nurDruckbar(v.String()); b != v.String() {
				v.SetString(b)
			}
		}
	}
}
