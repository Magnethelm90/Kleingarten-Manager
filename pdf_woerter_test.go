package main

import (
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
)

// Wortgenaue PDF-Prüfung mit pdftotext -bbox (Poppler): Jedes Wort hat einen Rahmen. Gemeldet wird
// Text, der im nicht bedruckbaren Rand oder außerhalb der Seite liegt (zu lange Zeilen ohne
// Umbruch), und Text, der anderen Text überdeckt (zu enge Zeilen, Spalten, Kästchen).

var (
	bboxSeite = regexp.MustCompile(`<page width="([\d.]+)" height="([\d.]+)">`)
	bboxWort  = regexp.MustCompile(`<word xMin="([\d.-]+)" yMin="([\d.-]+)" xMax="([\d.-]+)" yMax="([\d.-]+)">(.*?)</word>`)
)

// pdfRandPt: so viel Rand (in Punkt, gut 3 mm) bedrucken die meisten Drucker nicht.
const pdfRandPt = 9.0

type pdfWort struct {
	x0, y0, x1, y1 float64
	text           string
}

// pdftotextDa meldet, ob pdftotext installiert ist.
func pdftotextDa() bool {
	_, err := exec.LookPath("pdftotext")
	return err == nil
}

// rohDatum: 2026-12-27 oder 2026-12-27T12:42:00 gehört nicht in einen Brief oder eine Liste.
var rohDatum = regexp.MustCompile(`\b20\d\d-\d\d-\d\d`)

// pdfWortFehler liefert Beschreibungen aller Wörter außerhalb des bedruckbaren Bereichs und
// aller sich überdeckenden Wörter.
func pdfWortFehler(raw []byte) ([]string, error) {
	cmd := exec.Command("pdftotext", "-bbox", "-", "-")
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var fehler []string
	seiten := bytes.Split(out, []byte("<page "))
	for si, seite := range seiten[1:] {
		m := bboxSeite.FindSubmatch(append([]byte("<page "), seite...))
		if m == nil {
			continue
		}
		breite, _ := strconv.ParseFloat(string(m[1]), 64)
		hoehe, _ := strconv.ParseFloat(string(m[2]), 64)
		var woerter []pdfWort
		for _, w := range bboxWort.FindAllSubmatch(seite, -1) {
			var z [4]float64
			for i := range z {
				z[i], _ = strconv.ParseFloat(string(w[i+1]), 64)
			}
			woerter = append(woerter, pdfWort{z[0], z[1], z[2], z[3], string(w[5])})
		}
		for _, w := range woerter {
			if rohDatum.MatchString(w.text) {
				fehler = append(fehler, fmt.Sprintf("Seite %d: Datum in Rohform %q (germanDate vergessen?)", si+1, kurz(w.text)))
			}
			if w.x0 < pdfRandPt || w.y0 < pdfRandPt || w.x1 > breite-pdfRandPt || w.y1 > hoehe-pdfRandPt {
				fehler = append(fehler, fmt.Sprintf("Seite %d: %q ragt in den Rand (x %.0f–%.0f, y %.0f–%.0f von %.0f×%.0f pt)",
					si+1, kurz(w.text), w.x0, w.x1, w.y0, w.y1, breite, hoehe))
			}
		}
		for i, a := range woerter {
			for _, b := range woerter[i+1:] {
				ix := min(a.x1, b.x1) - max(a.x0, b.x0)
				iy := min(a.y1, b.y1) - max(a.y0, b.y0)
				if ix <= 1 || iy <= 1 {
					continue
				}
				// einzelne Zeichen: Symbole im Lageplan (W, S, …) dürfen auf Beschriftungen liegen
				if len([]rune(a.text)) == 1 || len([]rune(b.text)) == 1 {
					continue
				}
				fa, fb := (a.x1-a.x0)*(a.y1-a.y0), (b.x1-b.x0)*(b.y1-b.y0)
				if ix*iy > 0.3*min(fa, fb) {
					fehler = append(fehler, fmt.Sprintf("Seite %d: %q überdeckt %q (bei x %.0f, y %.0f)", si+1, kurz(a.text), kurz(b.text), max(a.x0, b.x0), max(a.y0, b.y0)))
				}
			}
		}
	}
	return fehler, nil
}

func kurz(s string) string {
	if r := []rune(s); len(r) > 25 {
		return string(r[:25]) + "…"
	}
	return s
}
