package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Der Mac legt .DS_Store in jeden geöffneten Ordner; auch von Hand Hineinkopiertes ist keine Sicherung.
func TestFremdeDateiImSicherungsordner(t *testing.T) {
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st.snapshotBackup("Test")
	_, vorher := st.letzteSicherungMitName()
	fremd := filepath.Join(st.backupDir(), ".DS_Store")
	if err := os.WriteFile(fremd, []byte("kein JSON"), 0o600); err != nil {
		t.Fatal(err)
	}
	spaeter := time.Now().Add(time.Hour)
	if err := os.Chtimes(fremd, spaeter, spaeter); err != nil {
		t.Fatal(err)
	}
	if _, name := st.letzteSicherungMitName(); name != vorher {
		t.Errorf("jüngste Sicherung: %q statt %q", name, vorher)
	}
	if f := st.pruefeSicherung(); f != "" {
		t.Errorf("falsche Warnung: %s", f)
	}
}

// Wechselt ein Pächter am selben Tag den Garten und kommt in den Papierkorb, darf das Wiederherstellen nur den
// letzten Garten wieder öffnen.
func TestWiederherstellenOeffnetNurEinenGarten(t *testing.T) {
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	heute := time.Now().Format("2006-01-02")
	st.gartenOeffnenAb("p1", "5", "1", "Test", "2020-01-01")
	st.gartenWechsel("p1", "5", "7", "1", "Test")
	st.gartenSchliessen("p1", heute)
	st.gartenWiederOeffnen("p1", heute)
	offen := ""
	for _, e := range st.d.GartenHistorie {
		if e.Bis == "" {
			offen += e.Gartennr
		}
	}
	if offen != "7" {
		t.Errorf("offene Gärten: %q, erwartet nur 7", offen)
	}
}
