package main

import (
	"bytes"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/go-pdf/fpdf"
)

// Gemeinsame Hilfen für PDF-Antworten: Anzeige im Browser und »im PDF-Programm öffnen« (Druck im
// Programmfenster). Der Erzeuger liefert PDF, Dateinamen und ggf. einen Fehler.

type pdfErzeuger func(r *http.Request) ([]byte, string, error)

func (a *App) pdfAnzeigen(bau pdfErzeuger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pdf, name, err := bau(r)
		if err != nil {
			writeErr(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		dateiKopf(w, "inline", name)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(pdf)
	}
}

func (a *App) pdfOeffnen(bau pdfErzeuger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pdf, name, err := bau(r)
		if err != nil {
			writeErr(w, err)
			return
		}
		full, err := a.st.schreibeDruckdatei(name, pdf)
		if err != nil {
			writeErr(w, err)
			return
		}
		openPathFn(full)
		writeJSON(w, 200, map[string]string{"datei": filepath.ToSlash(filepath.Join(druckOrdner, filepath.Base(full)))})
	}
}

// neuesPDF legt ein A4-Dokument mit den Schriften des Programms an.
func neuesPDF(s Settings, titel string, quer bool) *fpdf.Fpdf {
	ori := "P"
	if quer {
		ori = "L"
	}
	pdf := fpdf.New(ori, "mm", "A4", "")
	pdf.AddUTF8FontFromBytes("lib", "", fontRegular)
	pdf.AddUTF8FontFromBytes("lib", "B", fontBold)
	pdf.SetMargins(leftX, 12, 20)
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetTitle(titel, true)
	pdf.SetAuthor(s.VereinName, true)
	pdf.SetCreator(appName, true)
	return pdf
}

// pdfBytes schreibt das fertige PDF. Die Schriftbibliothek kennt nur Zeichen bis U+FFFF und bricht bei anderen
// (z. B. Emoji) mit einem Laufzeitfehler ab; die Daten werden zwar beim Speichern bereinigt, falls trotzdem ein
// solches Zeichen durchrutscht, gibt es hier eine verständliche Meldung statt eines Absturzes.
func pdfBytes(pdf *fpdf.Fpdf) (out []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, bad("Das PDF ließ sich nicht erstellen: Ein Text enthält ein Zeichen, das die Schrift nicht kennt (z. B. ein Emoji). Bitte den Text ändern.")
		}
	}()
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

var langeWochentage = []string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"}

// dateiKopf setzt den Content-Disposition-Kopf einer Datei-Antwort (art: "inline" oder "attachment"). Der Name
// steht zweimal darin: als reiner ASCII-Ersatz (Umlaute umschrieben) für alte Programme und nach RFC 6266/5987
// UTF-8-kodiert, damit »Rechnung_…_Müller.pdf« in jedem Browser richtig ankommt. Anführungszeichen,
// Backslash und Steuerzeichen kommen in keiner der beiden Fassungen vor.
func dateiKopf(w http.ResponseWriter, art, name string) {
	w.Header().Set("Content-Disposition", art+`; filename="`+dateinameASCII(name)+`"; filename*=UTF-8''`+dateinameKodiert(name))
}

var umschrift = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "Ä", "Ae", "Ö", "Oe", "Ü", "Ue", "ß", "ss", "–", "-", "—", "-")

func dateinameASCII(name string) string {
	var b strings.Builder
	for _, r := range umschrift.Replace(name) {
		switch {
		case r < 0x20 || r >= 0x7f || r == '"' || r == '\\':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// dateinameKodiert kodiert nach RFC 5987: nur attr-char bleibt stehen, alles andere wird zu %XX (UTF-8-Bytes).
func dateinameKodiert(name string) string {
	const erlaubt = "!#$&+-.^_`|~"
	var b strings.Builder
	for _, c := range []byte(name) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte(erlaubt, c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
