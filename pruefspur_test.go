package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// Prüfspur der Kasse: Zahlungen und Ausgaben stehen im Änderungsprotokoll, gelöschte Ausgaben liegen im
// Papierkorb; dazu die Härtungen aus der Sicherheitsdurchsicht (getrennte Sperren, Zwischenspeicher, Dateinamen).

func auditEnthaelt(app *App, text string) bool {
	app.st.mu.Lock()
	defer app.st.mu.Unlock()
	for _, e := range app.st.d.AuditLog {
		if strings.Contains(e.Aktion, text) {
			return true
		}
	}
	return false
}

func TestZahlungImProtokoll(t *testing.T) {
	app, h := newTestApp(t)
	pid := decode[Paechter](t, do(h, "POST", "/api/admin/paechter", map[string]any{"mitgliedsnr": "35-95", "name": "Zahler", "gartengroesse": 300})).ID
	do(h, "PUT", "/api/ablesung/"+pid+"?year=2025", Ablesung{WasserVJ: fp(148), WasserAkt: fp(191), StromVJ: fp(2136), StromAkt: fp(2302), Stunden: fp(20), Abschlag: 150})
	do(h, "POST", "/api/invoices/issue?year=2025", issueReq{})
	st := decode[stateResp](t, do(h, "GET", "/api/state?year=2025", nil))
	alt := st.Issued[pid].ID
	nr := st.Archive[0].Nummer

	if rec := do(h, "PUT", "/api/payment/"+alt, paymentReq{BezahltAm: "2026-01-20", BezahltBetrag: fp(50)}); rec.Code != 200 {
		t.Fatalf("Zahlung: %d %s", rec.Code, rec.Body)
	}
	if !auditEnthaelt(app, "Zahlung eingetragen: Rechnung "+nr+", 50,00 € am 20.01.2026") {
		t.Errorf("Zahlung fehlt im Protokoll: %+v", app.st.d.AuditLog)
	}
	do(h, "PUT", "/api/payment/"+alt, paymentReq{BezahltAm: "2026-01-21", BezahltBetrag: fp(60)})
	if !auditEnthaelt(app, "Zahlung geändert: Rechnung "+nr+", 60,00 € am 21.01.2026 (vorher 50,00 € am 20.01.2026)") {
		t.Errorf("Änderung fehlt im Protokoll")
	}
	n := len(app.st.d.AuditLog)
	do(h, "PUT", "/api/payment/"+alt, paymentReq{BezahltAm: "2026-01-21", BezahltBetrag: fp(60), Notiz: "nur Notiz"})
	if len(app.st.d.AuditLog) != n {
		t.Errorf("reine Notiz-Änderung sollte nicht als Zahlung protokolliert werden")
	}
	do(h, "PUT", "/api/payment/"+alt, paymentReq{})
	if !auditEnthaelt(app, "Zahlung entfernt: Rechnung "+nr+" (vorher 60,00 € am 21.01.2026)") {
		t.Errorf("Entfernen fehlt im Protokoll")
	}

	// Nach dem Neu-Ausstellen nimmt die ersetzte Rechnung keine Zahlung mehr an; Entfernen bleibt möglich.
	do(h, "POST", "/api/invoices/issue?year=2025", issueReq{IDs: []string{pid}, Replace: true})
	if rec := do(h, "PUT", "/api/payment/"+alt, paymentReq{BezahltAm: "2026-02-01"}); rec.Code != http.StatusBadRequest {
		t.Errorf("Zahlung auf ersetzte Rechnung: %d", rec.Code)
	}
	if rec := do(h, "PUT", "/api/payment/"+alt, paymentReq{}); rec.Code != 200 {
		t.Errorf("Entfernen auf ersetzter Rechnung: %d", rec.Code)
	}
	neu := decode[stateResp](t, do(h, "GET", "/api/state?year=2025", nil)).Issued[pid].ID
	if rec := do(h, "PUT", "/api/payment/"+neu, paymentReq{BezahltAm: "2026-02-01"}); rec.Code != 200 {
		t.Errorf("Zahlung auf aktuelle Rechnung: %d", rec.Code)
	}
}

func TestAusgabenImProtokollUndPapierkorb(t *testing.T) {
	app, h := newTestApp(t)
	a1 := decode[Ausgabe](t, do(h, "POST", "/api/admin/ausgaben?year=2025", Ausgabe{Datum: "2025-04-01", Beschreibung: "Saatgut", Betrag: 12.5}))
	if !auditEnthaelt(app, "Ausgabe 2025 erfasst: Saatgut, 12,50 € am 01.04.2025") {
		t.Errorf("Erfassen fehlt im Protokoll")
	}
	do(h, "PUT", "/api/admin/ausgaben/"+a1.ID+"/geprueft?year=2025", map[string]any{"geprueft": true})
	if !auditEnthaelt(app, "Ausgabe 2025 geprüft: Saatgut") {
		t.Errorf("Prüfhaken fehlt im Protokoll")
	}

	// Stand für den »anderen Rechner« merken, dann hier löschen
	datei := decode[abgleichDatei](t, do(h, "GET", "/api/admin/abgleich", nil))
	del := decode[map[string]any](t, do(h, "DELETE", "/api/admin/ausgaben/"+a1.ID+"?year=2025", nil))
	if del["papierkorbId"] == "" || del["papierkorbId"] == nil {
		t.Fatalf("kein Papierkorb: %v", del)
	}
	if !auditEnthaelt(app, "Ausgabe 2025 gelöscht: Saatgut") {
		t.Errorf("Löschen fehlt im Protokoll")
	}
	pk := decode[[]papierkorbZeile](t, do(h, "GET", "/api/admin/papierkorb", nil))
	if len(pk) != 1 || pk[0].Art != "ausgabe" || pk[0].ArtText != "Ausgabe" {
		t.Fatalf("Papierkorb: %+v", pk)
	}
	// Der Abgleich mit dem anderen Rechner bringt die gelöschte Ausgabe nicht zurück.
	do(h, "POST", "/api/admin/abgleich?anwenden=1", datei)
	if k := decode[kassenbericht](t, do(h, "GET", "/api/admin/kassenbericht?year=2025", nil)); len(k.Ausgaben) != 0 {
		t.Errorf("gelöschte Ausgabe per Abgleich zurück: %+v", k.Ausgaben)
	}
	// Wiederherstellen: mit allen Angaben, auch dem Prüfhaken
	if rec := do(h, "POST", "/api/admin/papierkorb/"+pk[0].ID+"/wiederherstellen", nil); rec.Code != 200 {
		t.Fatalf("Wiederherstellen: %d %s", rec.Code, rec.Body)
	}
	k := decode[kassenbericht](t, do(h, "GET", "/api/admin/kassenbericht?year=2025", nil))
	if len(k.Ausgaben) != 1 || k.Ausgaben[0].ID != a1.ID || k.Ausgaben[0].Betrag != 12.5 || !k.Ausgaben[0].Geprueft {
		t.Errorf("Ausgabe nicht vollständig zurück: %+v", k.Ausgaben)
	}
}

// Wer das Kassenprüfer-Passwort mehrfach falsch eingibt, sperrt nicht den Admin aus (und umgekehrt).
func TestGetrennteFehlversuchsSperren(t *testing.T) {
	_, h := newTestApp(t)
	do(h, "POST", "/api/admin/password", map[string]any{"new": "admin1234"})
	c := do(h, "POST", "/api/admin/login", map[string]any{"password": "admin1234"}).Result().Cookies()[0]
	do(h, "POST", "/api/admin/pruef-password", map[string]any{"new": "pruef1234"}, c)
	for i := 0; i < 5; i++ {
		do(h, "POST", "/api/pruef/login", map[string]any{"password": "falsch"})
	}
	if rec := do(h, "POST", "/api/pruef/login", map[string]any{"password": "pruef1234"}); rec.Code != http.StatusTooManyRequests {
		t.Errorf("Prüfer-Zugang sollte gesperrt sein: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/admin/login", map[string]any{"password": "admin1234"}); rec.Code != 200 {
		t.Errorf("Admin wurde durch Prüfer-Fehlversuche ausgesperrt: %d %s", rec.Code, rec.Body)
	}
}

// Während das Passwort geprüft wird, bleibt die Datensperre frei: Das übrige Programm läuft weiter.
func TestAnmeldungHaeltDatensperreNichtFest(t *testing.T) {
	app, h := newTestApp(t)
	do(h, "POST", "/api/admin/password", map[string]any{"new": "admin1234"})
	app.adminSperre.mu.Lock() // eine laufende Anmeldung nachstellen
	fertig := make(chan int, 1)
	go func() { fertig <- do(h, "POST", "/api/admin/login", map[string]any{"password": "admin1234"}).Code }()
	time.Sleep(50 * time.Millisecond)
	frei := app.st.mu.TryLock()
	if frei {
		app.st.mu.Unlock()
	}
	app.adminSperre.mu.Unlock()
	if code := <-fertig; code != 200 {
		t.Errorf("Anmeldung: %d", code)
	}
	if !frei {
		t.Error("Die Anmeldung hält die Datensperre fest")
	}
}

func TestPasswortwechselGleichzeitig(t *testing.T) {
	app, h := newTestApp(t)
	do(h, "POST", "/api/admin/password", map[string]any{"new": "admin1234"})
	c := do(h, "POST", "/api/admin/login", map[string]any{"password": "admin1234"}).Result().Cookies()[0]
	if rec := do(h, "POST", "/api/admin/password", map[string]any{"old": "falsch123", "new": "neu123456"}, c); rec.Code != http.StatusBadRequest {
		t.Errorf("falsches altes Passwort: %d", rec.Code)
	}
	rec := do(h, "POST", "/api/admin/password", map[string]any{"old": "admin1234", "new": "neu123456"}, c)
	if rec.Code != 200 {
		t.Fatalf("Wechsel: %d %s", rec.Code, rec.Body)
	}
	app.st.mu.Lock()
	ok := checkPasswordAgainst(app.st.d.Admin, "neu123456")
	app.st.mu.Unlock()
	if !ok {
		t.Error("neues Passwort nicht gespeichert")
	}
}

func TestStatischMerktKeineFehlendenDateien(t *testing.T) {
	s := neuerStatischerServer(fstest.MapFS{"app.js": {Data: []byte("x")}}, http.NotFoundHandler())
	for _, p := range []string{"/a.js", "/b.css", "/c.html", "/app.js"} {
		s.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", p, nil))
	}
	if len(s.dateien) != 1 {
		t.Errorf("Zwischenspeicher: %d Einträge, erwartet 1", len(s.dateien))
	}
}

func TestOrdnerOeffnenNurVorhandeneJahre(t *testing.T) {
	_, h := newTestApp(t)
	if rec := do(h, "POST", "/api/open-folder", map[string]any{"which": "rechnungen", "year": 99999}); rec.Code != http.StatusNotFound {
		t.Errorf("unbekanntes Jahr: %d", rec.Code)
	}
}

func TestDateiKopf(t *testing.T) {
	rec := httptest.NewRecorder()
	dateiKopf(rec, "inline", "Rechnung_2025-1_Müller \"Haus\"\\x.pdf")
	got := rec.Header().Get("Content-Disposition")
	want := `inline; filename="Rechnung_2025-1_Mueller _Haus__x.pdf"; filename*=UTF-8''Rechnung_2025-1_M%C3%BCller%20%22Haus%22%5Cx.pdf`
	if got != want {
		t.Errorf("Content-Disposition\n got %s\nwant %s", got, want)
	}
}

func TestSitzungenAufraeumen(t *testing.T) {
	jetzt := time.Now()
	m := map[string]time.Time{"alt": jetzt.Add(-time.Minute), "neu": jetzt.Add(time.Hour)}
	sitzungenAufraeumen(m, jetzt)
	if len(m) != 1 || m["neu"].IsZero() {
		t.Errorf("Sitzungen: %v", m)
	}
}

// rechnungMitZahlung legt einen Pächter an, stellt die Rechnung aus und vermerkt sie als voll bezahlt.
func rechnungMitZahlung(t *testing.T, app *App, h http.Handler) (pid string, x *Rechnung) {
	t.Helper()
	pid = decode[Paechter](t, do(h, "POST", "/api/admin/paechter", map[string]any{"mitgliedsnr": "35-95", "name": "Zahler", "gartengroesse": 300})).ID
	do(h, "PUT", "/api/ablesung/"+pid+"?year=2025", Ablesung{WasserVJ: fp(148), WasserAkt: fp(191), StromVJ: fp(2136), StromAkt: fp(2302), Stunden: fp(20), Abschlag: 150})
	do(h, "POST", "/api/invoices/issue?year=2025", issueReq{})
	id := decode[stateResp](t, do(h, "GET", "/api/state?year=2025", nil)).Issued[pid].ID
	if rec := do(h, "PUT", "/api/payment/"+id, paymentReq{BezahltAm: "2026-01-20"}); rec.Code != 200 {
		t.Fatalf("Zahlung: %d", rec.Code)
	}
	return pid, app.st.rechnungLocked(id)
}

// Neu ausstellen mit höherem Betrag: Die volle Zahlung galt für den alten Betrag, der Rest bleibt offen.
func TestNeuAusstellenUebernimmtGezahltenBetrag(t *testing.T) {
	app, h := newTestApp(t)
	pid, alt := rechnungMitZahlung(t, app, h)
	gezahlt := zuZahlen(alt)
	s := decode[stateResp](t, do(h, "GET", "/api/state?year=2025", nil)).Settings
	s.WasserPreis += 5
	do(h, "PUT", "/api/admin/settings", s)
	do(h, "POST", "/api/invoices/issue?year=2025", issueReq{IDs: []string{pid}, Replace: true})
	neu := app.st.rechnungLocked(decode[stateResp](t, do(h, "GET", "/api/state?year=2025", nil)).Issued[pid].ID)
	if neu == nil || neu.ID == alt.ID {
		t.Fatal("keine neue Rechnung")
	}
	if paidAmount(neu) != gezahlt || openAmount(neu) != round2(zuZahlen(neu)-gezahlt) || openAmount(neu) <= 0 {
		t.Errorf("gezahlt %.2f, neue Rechnung %.2f: bezahlt %.2f, offen %.2f", gezahlt, zuZahlen(neu), paidAmount(neu), openAmount(neu))
	}
	if !auditEnthaelt(app, "Rechnungen 2025 ausgestellt: 1, davon 1 neu ausgestellt (ersetzt)") {
		t.Error("Neu-Ausstellen fehlt im Protokoll")
	}
	// gleicher Betrag: bleibt »voll bezahlt« ohne festen Betrag
	do(h, "POST", "/api/invoices/issue?year=2025", issueReq{IDs: []string{pid}, Replace: true})
	drei := app.st.rechnungLocked(decode[stateResp](t, do(h, "GET", "/api/state?year=2025", nil)).Issued[pid].ID)
	if drei.BezahltBetrag == nil || *drei.BezahltBetrag != gezahlt {
		t.Errorf("dritte Fassung: bezahlt %v", drei.BezahltBetrag)
	}
}

// Rücknahme einer Gutschrift: Die Zahlung bleibt, was sie war; der zurückgenommene Betrag ist wieder offen.
func TestGutschriftRuecknahmeBehaeltZahlung(t *testing.T) {
	app, h := newTestApp(t)
	_, x := rechnungMitZahlung(t, app, h)
	if rec := do(h, "PUT", "/api/payment/"+x.ID, paymentReq{}); rec.Code != 200 {
		t.Fatal("Zahlung entfernen")
	}
	if rec := do(h, "POST", "/api/admin/rechnungen/"+x.ID+"/gutschrift", map[string]any{"betrag": 20, "grund": "Wasserrohrbruch"}); rec.Code != 200 {
		t.Fatalf("Gutschrift: %d %s", rec.Code, rec.Body)
	}
	do(h, "PUT", "/api/payment/"+x.ID, paymentReq{BezahltAm: "2026-01-20"}) // voll bezahlt nach Gutschrift
	gezahlt := paidAmount(x)
	do(h, "DELETE", "/api/admin/rechnungen/"+x.ID+"/gutschrift", nil)
	if paidAmount(x) != gezahlt || openAmount(x) != 20 {
		t.Errorf("nach Rücknahme: bezahlt %.2f (vorher %.2f), offen %.2f, erwartet 20", paidAmount(x), gezahlt, openAmount(x))
	}
}

func TestKasseAnfangsbestandImProtokoll(t *testing.T) {
	app, h := newTestApp(t)
	if rec := do(h, "PUT", "/api/admin/anfangsbestand?year=2025", map[string]any{"betrag": 123.4}); rec.Code != 200 {
		t.Fatalf("Anfangsbestand: %d %s", rec.Code, rec.Body)
	}
	if !auditEnthaelt(app, "Kasse 2025: Anfangsbestand 123,40 € (vorher") {
		t.Errorf("Anfangsbestand fehlt im Protokoll: %+v", app.st.d.AuditLog)
	}
}

// Zahlt jemand trotz Gutschrift den alten vollen Betrag, ist das eine Überzahlung – kein »genau bezahlt«.
func TestKontoauszugUeberzahlungTrotzGutschrift(t *testing.T) {
	app, h := newTestApp(t)
	_, x := rechnungMitZahlung(t, app, h)
	do(h, "PUT", "/api/payment/"+x.ID, paymentReq{})
	do(h, "POST", "/api/admin/rechnungen/"+x.ID+"/gutschrift", map[string]any{"betrag": 20, "grund": "Rohrbruch"})
	brutto := round2(absf(x.Result.Gesamt))
	rec := do(h, "POST", "/api/admin/kontoauszug/buchen", map[string]any{"zahlungen": []map[string]any{
		{"rechnungId": x.ID, "datum": "2026-01-20", "betrag": brutto, "fingerprint": "0123456789abcdef01234567"}}})
	if rec.Code != 200 {
		t.Fatalf("buchen: %d %s", rec.Code, rec.Body)
	}
	if paidAmount(x) != brutto || openAmount(x) != -20 {
		t.Errorf("bezahlt %.2f (überwiesen %.2f), offen %.2f, erwartet -20 (Guthaben)", paidAmount(x), brutto, openAmount(x))
	}
}

// Die Beitragsübersicht rechnet wie die Seite »Zahlungen«: Gutschriften mindern den offenen Betrag.
func TestBeitragskontoMitGutschrift(t *testing.T) {
	app, h := newTestApp(t)
	pid, x := rechnungMitZahlung(t, app, h)
	do(h, "PUT", "/api/payment/"+x.ID, paymentReq{})
	do(h, "POST", "/api/admin/rechnungen/"+x.ID+"/gutschrift", map[string]any{"betrag": 20, "grund": "Rohrbruch"})
	do(h, "PUT", "/api/payment/"+x.ID, paymentReq{BezahltAm: "2026-01-20", BezahltBetrag: fp(50)})
	app.st.mu.Lock()
	k, _ := app.st.beitragskontoLocked(pid)
	app.st.mu.Unlock()
	if len(k.Zeilen) != 1 || k.Zeilen[0].Offen != openAmount(x) || k.Saldo != openAmount(x) {
		t.Errorf("Konto: %+v, Zahlungen sagt offen %.2f", k.Zeilen, openAmount(x))
	}
}
