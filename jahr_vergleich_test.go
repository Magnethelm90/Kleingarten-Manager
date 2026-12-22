package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

// Der Jahreswechsel darf die Berichte des abgeschlossenen Jahres nicht verändern – auch dann nicht, wenn vorher ein
// Pächter in den Papierkorb gelegt wurde (die eingefrorene Kopie enthält ihn weiterhin).
func TestJahreswechselAendertBerichteNicht(t *testing.T) {
	_, h := newTestApp(t)
	if rec := do(h, "POST", "/api/admin/beispieldaten", nil); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	st := decode[stateResp](t, do(h, "GET", "/api/state", nil))
	weg := st.Paechter[0].ID
	if rec := do(h, "DELETE", "/api/admin/paechter/"+weg, nil); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	pfade := []string{"kassenbericht", "jahresmeldung", "stundenkonto", "haushalt", "kassenpruefung", "zaehler-fehlen", "barkasse", "spenden/jahr"}
	lese := func() map[string]any {
		out := map[string]any{}
		for _, p := range pfade {
			rec := do(h, "GET", "/api/admin/"+p+"?year="+yearKey(st.Year), nil)
			var v any
			if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
				t.Fatalf("%s: %d %s", p, rec.Code, rec.Body.String())
			}
			out[p] = v
		}
		s := decode[map[string]any](t, do(h, "GET", "/api/state?year="+yearKey(st.Year), nil))
		for _, k := range []string{"paechter", "results", "issued", "archive", "hinweise"} {
			out["state."+k] = s[k]
		}
		return out
	}
	vorher := lese()
	if rec := do(h, "POST", "/api/admin/jahreswechsel", nil); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	nachher := lese()
	for k := range vorher {
		if k == "jahresmeldung" {
			// freie Gärten zählt die Meldung nur im laufenden Jahr (Zeilen 0 und 2)
			for _, m := range []any{vorher[k], nachher[k]} {
				z := m.(map[string]any)["zeilen"].([]any)
				z[0], z[2] = nil, nil
			}
		}
		vergleiche(t, k, vorher[k], nachher[k])
	}
}

func vergleiche(t *testing.T, wo string, a, b any) {
	if reflect.DeepEqual(a, b) {
		return
	}
	if x, ok := a.(map[string]any); ok {
		if y, ok := b.(map[string]any); ok {
			for k := range x {
				vergleiche(t, wo+"."+k, x[k], y[k])
			}
			for k := range y {
				if _, ok := x[k]; !ok {
					t.Errorf("%s.%s: neu nach dem Jahreswechsel: %v", wo, k, y[k])
				}
			}
			return
		}
	}
	x, ok1 := a.([]any)
	y, ok2 := b.([]any)
	if ok1 && ok2 && len(x) == len(y) {
		for i := range x {
			vergleiche(t, wo+"["+yearKey(i)+"]", x[i], y[i])
		}
		return
	}
	if ok1 && ok2 {
		t.Errorf("%s: %d Einträge vorher, %d nachher", wo, len(x), len(y))
		return
	}
	t.Errorf("%s: vorher %v, nachher %v", wo, a, b)
}
