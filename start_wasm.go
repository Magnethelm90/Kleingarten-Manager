//go:build js && wasm

package main

// Online-Demo: Das Programm läuft als WebAssembly im Browser-Tab, mit Beispieldaten in einem Dateisystem im
// Arbeitsspeicher (docs/demo/demo-fs.js). Ein Service Worker (docs/demo/sw.js) leitet die Anfragen der
// Oberfläche an kmAnfrage weiter. Nichts verlässt den Browser; beim Neuladen beginnt alles von vorn.

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"syscall/js"
	"time"
)

const demoPort = defaultPort

func main() {
	programmBeenden = func() {} // »Beenden« lässt die Demo weiterlaufen
	openMailFn = func(string) {}
	revealPathFn = func(string) {}
	st, err := openStore("/daten")
	if err != nil {
		js.Global().Call("kmFehler", err.Error())
		select {}
	}
	app := &App{st: st, port: demoPort, sessions: map[string]time.Time{}, psessions: map[string]time.Time{}}
	h := app.routes(http.NotFoundHandler())
	if rec := demoAnfrage(h, "POST", "/api/admin/beispieldaten", nil, nil); rec.Code >= 300 {
		js.Global().Call("kmFehler", "Beispieldaten: "+rec.Body.String())
		select {}
	}

	// kmAnfrage(methode, adresse, kopfzeilen, inhalt) → Promise<{status, kopf, inhalt}>
	js.Global().Set("kmAnfrage", js.FuncOf(func(this js.Value, args []js.Value) any {
		methode, adresse, kopf := args[0].String(), args[1].String(), args[2]
		var inhalt []byte
		if len(args) > 3 && !args[3].IsNull() && !args[3].IsUndefined() {
			inhalt = make([]byte, args[3].Get("length").Int())
			js.CopyBytesToGo(inhalt, args[3])
		}
		kopfzeilen := map[string]string{}
		if kopf.Type() == js.TypeObject {
			schluessel := js.Global().Get("Object").Call("keys", kopf)
			for i := 0; i < schluessel.Length(); i++ {
				k := schluessel.Index(i).String()
				kopfzeilen[k] = kopf.Get(k).String()
			}
		}
		return js.Global().Get("Promise").New(js.FuncOf(func(this js.Value, p []js.Value) any {
			erfuellt := p[0]
			go func() { // im eigenen Goroutine: Dateizugriffe brauchen die Ereignisschleife des Browsers
				rec := demoAnfrage(h, methode, adresse, kopfzeilen, inhalt)
				antwort := js.Global().Get("Object").New()
				antwort.Set("status", rec.Code)
				kopf := js.Global().Get("Object").New()
				for k, v := range rec.Header() {
					if len(v) > 0 {
						kopf.Set(k, v[0])
					}
				}
				antwort.Set("kopf", kopf)
				b := rec.Body.Bytes()
				daten := js.Global().Get("Uint8Array").New(len(b))
				js.CopyBytesToJS(daten, b)
				antwort.Set("inhalt", daten)
				erfuellt.Invoke(antwort)
			}()
			return nil
		}))
	}))
	js.Global().Call("kmBereit", appVersion)
	select {}
}

// demoAnfrage spielt eine Anfrage der Oberfläche gegen das Programm ab, als käme sie über 127.0.0.1.
func demoAnfrage(h http.Handler, methode, adresse string, kopf map[string]string, inhalt []byte) (rec *httptest.ResponseRecorder) {
	defer func() { // auch eine ungültige Adresse (NewRequest) darf die Demo nicht beenden
		if f := recover(); f != nil {
			rec = httptest.NewRecorder()
			writeJSON(rec, http.StatusInternalServerError, map[string]string{"error": fmt.Sprint("Interner Fehler: ", f)})
		}
	}()
	var body io.Reader = http.NoBody
	if len(inhalt) > 0 {
		body = bytes.NewReader(inhalt)
	}
	req := httptest.NewRequest(methode, adresse, body)
	req.Host = "127.0.0.1:" + strconv.Itoa(demoPort)
	req.RemoteAddr = "127.0.0.1:1"
	for k, v := range kopf {
		req.Header.Set(k, v)
	}
	req.Header.Del("Origin")
	if methode != http.MethodGet && methode != http.MethodHead && req.Header.Get("X-GA-Request") == "" {
		req.Header.Set("X-GA-Request", "1") // Formular-Uploads ohne eigenen Kopf, z. B. aus einem <form>
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}
