package main

import (
	"testing"
	"time"
)

func nwRechnung(id, status string, gesamt float64) *Rechnung {
	return &Rechnung{ID: id, Jahr: 2026, PaechterID: "p1", Nummer: "100-1", Version: 1, Status: status, Result: Result{Gesamt: gesamt, Vollstaendig: true}}
}

// Die Lastschrift gehörte zur alten Rechnung; sie wurde neu ausgestellt und hat die Zahlung übernommen.
// Kommt das Geld zurück, muss die gültige Rechnung wieder offen sein.
func TestRuecklastschriftNachNeuausstellung(t *testing.T) {
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	alt, neu := nwRechnung("r1", statusErsetzt, 100), nwRechnung("r2", statusGueltig, 100)
	alt.BezahltAm, neu.BezahltAm = "2026-11-02", "2026-11-02"
	st.d.Rechnungen = []*Rechnung{alt, neu}
	st.bucheLastschriftLocked(LastschriftLauf{Art: "rechnungen", Jahr: 2026, Faellig: "2026-11-02"}, LastschriftPosten{RechnungID: "r1", PaechterID: "p1", Betrag: 100}, -1)
	if o := openAmount(neu); o != 100 {
		t.Errorf("offen: %.2f statt 100", o)
	}
}

var _ = time.Now
