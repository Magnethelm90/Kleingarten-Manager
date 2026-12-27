package main

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"io"
	"testing"
)

// nanDrin: Steht in dieser Antwort »NaN« oder »+Inf«? In PDF- und Zip-Dateien (auch Excel) ist der Text gepackt: Dort wird
// ausgepackt, denn in den gepackten Bytes kommt »NaN« nur zufällig vor und ein echtes »NaN« fiele nicht auf.
func nanDrin(b []byte) bool {
	utf16 := func(s string) []byte { // so stehen Texte in den Seiteninhalten der PDF-Dateien
		out := []byte{}
		for i := 0; i < len(s); i++ {
			out = append(out, 0, s[i])
		}
		return out
	}
	switch {
	case bytes.HasPrefix(b, []byte("%PDF")):
		for _, teil := range bytes.Split(b, []byte("stream\n"))[1:] {
			zr, err := zlib.NewReader(bytes.NewReader(teil))
			if err != nil {
				continue // Ende eines Stroms oder ungepackt (Bilder)
			}
			roh, _ := io.ReadAll(zr)
			if bytes.Contains(roh, utf16("NaN")) || bytes.Contains(roh, utf16("+Inf")) {
				return true
			}
		}
		return false
	case bytes.HasPrefix(b, []byte("PK\x03\x04")):
		zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return false
		}
		for _, f := range zr.File {
			rc, err := f.Open()
			if err != nil {
				continue
			}
			roh, _ := io.ReadAll(rc)
			rc.Close()
			if nanDrin(roh) {
				return true
			}
		}
		return false
	case bytes.HasPrefix(b, []byte("\x89PNG")), bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return false
	}
	return bytes.Contains(b, []byte("NaN")) || bytes.Contains(b, []byte("+Inf"))
}

// Der Helfer muss ein echtes »NaN« in PDF und Excel finden, sonst prüfen die Rundgänge über alle Routen nichts.
func TestNanDrin(t *testing.T) {
	pdfMit := func(text string) []byte {
		pdf := neuesPDF(defaultSettings(), "Probe", false)
		pdf.AddPage()
		pdf.SetFont("lib", "", 10)
		pdf.Text(20, 40, text)
		b, err := pdfBytes(pdf)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	xlsxMit := func(text string) []byte {
		b, err := writeXLSX("Probe", []float64{10}, [][]xCell{{{text, stNormal}}})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for text, soll := range map[string]bool{"Summe NaN €": true, "Summe +Inf €": true, "Summe 12,00 €": false} {
		for art, b := range map[string][]byte{"PDF": pdfMit(text), "Excel": xlsxMit(text), "Text": []byte(text)} {
			if nanDrin(b) != soll {
				t.Errorf("%s mit %q: %v", art, text, !soll)
			}
		}
	}
	if nanDrin([]byte("\xff\xd8\xffNaN")) {
		t.Error("Zufallstreffer in einem Bild")
	}
}
