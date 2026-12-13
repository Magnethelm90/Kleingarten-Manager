package main

// Statische Prüfung der »Fallen« aus CLAUDE.md: Der Test liest den eigenen Quelltext (go/ast, go/types) und meldet
// Muster, die hier schon einmal zu Fehlern geführt haben. Er braucht keine weiteren Bibliotheken und läuft bei jedem
// »go test« mit. Jede Meldung nennt Datei und Zeile; ist ein Fund ausnahmsweise gewollt, den Code so umstellen,
// dass die Regel eingehalten wird (z. B. Längenprüfung vor dem Ausschneiden), statt hier Ausnahmen einzutragen.

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
)

type quelltext struct {
	fset  *token.FileSet
	files []*ast.File
	info  *types.Info
}

var (
	quelltextEinmal sync.Once
	quelltextDaten  *quelltext
	quelltextFehler error
)

// ladeQuelltext liest alle Go-Dateien des Pakets (ohne Tests) für Linux/amd64 ohne cgo und prüft die Typen.
func ladeQuelltext(t *testing.T) *quelltext {
	t.Helper()
	quelltextEinmal.Do(func() {
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = "linux", "amd64", false
		q := &quelltext{fset: token.NewFileSet(), info: &types.Info{
			Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}}}
		eintraege, err := os.ReadDir(".")
		if err != nil {
			quelltextFehler = err
			return
		}
		for _, e := range eintraege {
			n := e.Name()
			if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
				continue
			}
			if ok, err := ctx.MatchFile(".", n); err != nil || !ok {
				continue
			}
			f, err := parser.ParseFile(q.fset, n, nil, 0)
			if err != nil {
				quelltextFehler = err
				return
			}
			q.files = append(q.files, f)
		}
		var fehler []string
		conf := types.Config{Importer: importer.ForCompiler(q.fset, "source", nil), Error: func(err error) {
			if len(fehler) < 5 {
				fehler = append(fehler, err.Error())
			}
		}}
		_, _ = conf.Check("main", q.fset, q.files, q.info)
		if len(fehler) > 0 {
			quelltextFehler = fmt.Errorf("Typprüfung unvollständig: %s", strings.Join(fehler, "; "))
			return
		}
		quelltextDaten = q
	})
	if quelltextFehler != nil {
		t.Fatal(quelltextFehler)
	}
	return quelltextDaten
}

func (q *quelltext) stelle(p token.Pos) string {
	pos := q.fset.Position(p)
	return fmt.Sprintf("%s:%d", pos.Filename, pos.Line)
}

// funktionen ruft fn für jede Funktion mit Rumpf auf.
func (q *quelltext) funktionen(fn func(fd *ast.FuncDecl)) {
	for _, f := range q.files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
				fn(fd)
			}
		}
	}
}

func meldeAlle(t *testing.T, regel string, funde []string) {
	t.Helper()
	sort.Strings(funde)
	for _, f := range funde {
		t.Errorf("%s: %s", regel, f)
	}
}

// TestFalleMonateRechnen: Monate und Jahre nur mit monateDazu (sonst wird aus dem 31.01. + 1 Monat der 03.03.
// und aus dem 29.02. + 1 Jahr der 01.03.).
func TestFalleMonateRechnen(t *testing.T) {
	q := ladeQuelltext(t)
	var funde []string
	q.funktionen(func(fd *ast.FuncDecl) {
		if fd.Name.Name == "monateDazu" {
			return
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) != 3 {
				return true
			}
			if se, ok := c.Fun.(*ast.SelectorExpr); ok && se.Sel.Name == "AddDate" {
				for _, a := range c.Args[:2] {
					if tv, ok := q.info.Types[a]; !ok || tv.Value == nil || tv.Value.String() != "0" {
						funde = append(funde, fmt.Sprintf("%s (%s): AddDate mit Monaten/Jahren – monateDazu verwenden", q.stelle(c.Pos()), fd.Name.Name))
						break
					}
				}
			}
			return true
		})
	})
	meldeAlle(t, "Monate", funde)
}

// TestFalleEinzelneStellen: PDF nur über pdfBytes ausgeben, Download-Köpfe nur über dateiKopf setzen.
func TestFalleEinzelneStellen(t *testing.T) {
	q := ladeQuelltext(t)
	var funde []string
	q.funktionen(func(fd *ast.FuncDecl) {
		name := fd.Name.Name
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				se, ok := x.Fun.(*ast.SelectorExpr)
				if !ok || name == "pdfBytes" || (se.Sel.Name != "Output" && se.Sel.Name != "OutputFileAndClose" && se.Sel.Name != "OutputAndClose") {
					return true
				}
				if tv, ok := q.info.Types[se.X]; ok && strings.Contains(tv.Type.String(), "fpdf") {
					funde = append(funde, fmt.Sprintf("%s (%s): PDF mit pdfBytes(pdf) beenden", q.stelle(x.Pos()), name))
				}
			case *ast.BasicLit:
				if x.Kind == token.STRING && strings.Contains(strings.ToLower(x.Value), "content-disposition") && name != "dateiKopf" {
					funde = append(funde, fmt.Sprintf("%s (%s): Download-Kopf nur über dateiKopf(w, art, name)", q.stelle(x.Pos()), name))
				}
			}
			return true
		})
	})
	meldeAlle(t, "Einzelstelle", funde)
}

// TestFalleTextAusschneiden: Gespeicherte Texte (Felder wie Datum, Von) können aus älteren Daten kaputt sein.
// Wer ein Feld mit fester Stelle ausschneidet (t.Datum[:4]), muss in derselben Funktion vorher die Länge oder die
// Gültigkeit prüfen (len(t.Datum), gueltigesDatum(t.Datum), uhrzeitGueltig(t.Von) …).
func TestFalleTextAusschneiden(t *testing.T) {
	q := ladeQuelltext(t)
	var funde []string
	q.funktionen(func(fd *ast.FuncDecl) {
		geprueft := map[string]bool{}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) == 0 {
				return true
			}
			fn := ""
			switch f := c.Fun.(type) {
			case *ast.Ident:
				fn = f.Name
			case *ast.SelectorExpr:
				fn = f.Sel.Name
			}
			if fn == "len" || strings.Contains(strings.ToLower(fn), "gueltig") || strings.HasPrefix(fn, "parse") {
				geprueft[types.ExprString(c.Args[0])] = true
			}
			return true
		})
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			s, ok := n.(*ast.SliceExpr)
			if !ok {
				return true
			}
			if _, feld := s.X.(*ast.SelectorExpr); !feld {
				return true // nur Felder; lokale Variablen prüft der Leser vor Ort
			}
			tv, ok := q.info.Types[s.X]
			if !ok {
				return true
			}
			if b, ok := tv.Type.Underlying().(*types.Basic); !ok || b.Info()&types.IsString == 0 {
				return true
			}
			fest := func(e ast.Expr) bool {
				if e == nil {
					return false
				}
				v, ok := q.info.Types[e]
				return ok && v.Value != nil
			}
			if (fest(s.Low) || fest(s.High)) && !geprueft[types.ExprString(s.X)] {
				funde = append(funde, fmt.Sprintf("%s (%s): %s ohne vorherige Längen- oder Gültigkeitsprüfung", q.stelle(s.Pos()), fd.Name.Name, types.ExprString(s)))
			}
			return true
		})
	})
	meldeAlle(t, "Ausschneiden", funde)
}

// ---------------------------------------------------------------- Datensperre (Store.mu)

// sperrAnalyse beschreibt für jede Funktion, wo sie auf geschützte Felder des Stores zugreift und was sie aufruft –
// jeweils getrennt nach »mit gehaltener Sperre« und »ohne«.
type sperrFunktion struct {
	decl        *ast.FuncDecl
	frei        []token.Pos                  // Zugriff auf Store.d o. ä. ohne gehaltene Sperre
	rufeFrei    map[types.Object][]token.Pos // Aufrufe ohne gehaltene Sperre
	rufeGesperr map[types.Object][]token.Pos // Aufrufe mit gehaltener Sperre
	goFrei      []token.Pos                  // Zugriffe in »go func(){…}()« ohne eigene Sperre
	rufeGo      []goRuf                      // Aufrufe in »go func(){…}()« ohne eigene Sperre
}

type goRuf struct {
	fn types.Object
	p  token.Pos
}

// geschuetzteFelder sind die Felder des Stores, die nur unter s.mu gelesen oder geschrieben werden.
var geschuetzteFelder = map[string]bool{"d": true, "gespeichert": true, "sperre": true, "sperrToken": true, "sperreVerloren": true,
	"zweiteZuletzt": true, "zweiteFehler": true, "zweiteBekannt": true, "zweiteVersuch": true, "sicherungGeprueft": true, "sicherungFehler": true}

func istStore(t types.Type) bool {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := t.(*types.Named)
	return ok && n.Obj().Name() == "Store" && n.Obj().Pkg() != nil && n.Obj().Pkg().Name() == "main"
}

// sperrAufruf erkennt x.mu.Lock() / x.mu.Unlock() mit x vom Typ *Store.
func (q *quelltext) sperrAufruf(c *ast.CallExpr) string {
	se, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	mu, ok := se.X.(*ast.SelectorExpr)
	if !ok || mu.Sel.Name != "mu" {
		return ""
	}
	if tv, ok := q.info.Types[mu.X]; !ok || !istStore(tv.Type) {
		return ""
	}
	return se.Sel.Name
}

// sperrBereiche liefert die Textbereiche eines Rumpfs, in denen die Sperre gehalten wird. Näherung: von Lock() bis
// zum nächsten Unlock() bzw. bis zum Ende bei »defer Unlock()«. Ein Unlock() in einem Block, der mit return,
// break oder continue endet und selbst kein Lock() enthält, ist ein früher Ausstieg und beendet den Bereich nicht.
func (q *quelltext) sperrBereiche(body *ast.BlockStmt) [][2]token.Pos {
	frueh := map[token.Pos]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		b, ok := n.(*ast.BlockStmt)
		if !ok || b == body || len(b.List) == 0 {
			return true
		}
		switch b.List[len(b.List)-1].(type) {
		case *ast.ReturnStmt, *ast.BranchStmt:
		default:
			return true
		}
		gesperrt := false
		for _, st := range b.List {
			es, ok := st.(*ast.ExprStmt)
			if !ok {
				continue
			}
			if c, ok := es.X.(*ast.CallExpr); ok {
				switch q.sperrAufruf(c) {
				case "Lock":
					gesperrt = true
				case "Unlock":
					if !gesperrt {
						frueh[c.Pos()] = true
					}
				}
			}
		}
		return true
	})
	type ereignis struct {
		p       token.Pos
		art     string
		verzoeg bool
	}
	var evs []ereignis
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false // eigene Bereiche (siehe goFrei)
		case *ast.DeferStmt:
			if k := q.sperrAufruf(x.Call); k != "" {
				evs = append(evs, ereignis{x.Pos(), k, true})
				return false
			}
		case *ast.CallExpr:
			if k := q.sperrAufruf(x); k != "" && !frueh[x.Pos()] {
				evs = append(evs, ereignis{x.Pos(), k, false})
			}
		}
		return true
	})
	sort.Slice(evs, func(i, j int) bool { return evs[i].p < evs[j].p })
	var bereiche [][2]token.Pos
	start := token.NoPos
	for _, e := range evs {
		switch {
		case e.art == "Lock" && !e.verzoeg:
			if start == token.NoPos {
				start = e.p
			}
		case e.art == "Unlock" && start != token.NoPos:
			ende := e.p
			if e.verzoeg {
				ende = body.End()
			}
			bereiche = append(bereiche, [2]token.Pos{start, ende})
			start = token.NoPos
		}
	}
	if start != token.NoPos {
		bereiche = append(bereiche, [2]token.Pos{start, body.End()})
	}
	return bereiche
}

func imBereich(bereiche [][2]token.Pos, p token.Pos) bool {
	for _, b := range bereiche {
		if p >= b[0] && p <= b[1] {
			return true
		}
	}
	return false
}

func (q *quelltext) feldZugriff(n ast.Node) bool {
	se, ok := n.(*ast.SelectorExpr)
	if !ok || !geschuetzteFelder[se.Sel.Name] {
		return false
	}
	tv, ok := q.info.Types[se.X]
	return ok && istStore(tv.Type)
}

func (q *quelltext) aufgerufen(c *ast.CallExpr) types.Object {
	var id *ast.Ident
	switch f := c.Fun.(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	}
	if id == nil {
		return nil
	}
	if o, ok := q.info.Uses[id].(*types.Func); ok {
		return o
	}
	return nil
}

func (q *quelltext) sperrAnalyse() map[types.Object]*sperrFunktion {
	fns := map[types.Object]*sperrFunktion{}
	q.funktionen(func(fd *ast.FuncDecl) {
		sf := &sperrFunktion{decl: fd, rufeFrei: map[types.Object][]token.Pos{}, rufeGesperr: map[types.Object][]token.Pos{}}
		fns[q.info.Defs[fd.Name]] = sf
		// Funktionsliterale haben eigene Sperrbereiche; ein Literal, das synchron unter der Sperre der äußeren
		// Funktion läuft (sort.Slice, Hilfsfunktionen), gilt dort als gesperrt – eine Goroutine nicht.
		var besuche func(body *ast.BlockStmt, aussen [][2]token.Pos, goroutine bool)
		besuche = func(body *ast.BlockStmt, aussen [][2]token.Pos, goroutine bool) {
			bereiche := append(append([][2]token.Pos{}, aussen...), q.sperrBereiche(body)...)
			ast.Inspect(body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.GoStmt:
					if fl, ok := x.Call.Fun.(*ast.FuncLit); ok {
						besuche(fl.Body, nil, true)
						for _, a := range x.Call.Args {
							ast.Inspect(a, func(m ast.Node) bool {
								if q.feldZugriff(m) && !imBereich(bereiche, m.Pos()) {
									sf.frei = append(sf.frei, m.Pos())
								}
								return true
							})
						}
						return false
					}
				case *ast.FuncLit:
					if x.Body != body {
						besuche(x.Body, bereiche, goroutine)
						return false
					}
				}
				if n == nil {
					return true
				}
				gesperrt := imBereich(bereiche, n.Pos())
				if q.feldZugriff(n) && !gesperrt {
					if goroutine {
						sf.goFrei = append(sf.goFrei, n.Pos())
					} else {
						sf.frei = append(sf.frei, n.Pos())
					}
				}
				if c, ok := n.(*ast.CallExpr); ok {
					if o := q.aufgerufen(c); o != nil {
						if gesperrt {
							sf.rufeGesperr[o] = append(sf.rufeGesperr[o], c.Pos())
						} else if goroutine {
							sf.rufeGo = append(sf.rufeGo, goRuf{o, c.Pos()})
						} else {
							sf.rufeFrei[o] = append(sf.rufeFrei[o], c.Pos())
						}
					}
				}
				return true
			})
		}
		besuche(fd.Body, nil, false)
	})
	return fns
}

// huelle berechnet die transitive Hülle einer Eigenschaft über Aufrufe (mitGesperrt: auch Aufrufe unter Sperre).
func huelle(fns map[types.Object]*sperrFunktion, start func(o types.Object, sf *sperrFunktion) bool, mitGesperrt bool) map[types.Object]bool {
	hat := map[types.Object]bool{}
	for o, sf := range fns {
		if start(o, sf) {
			hat[o] = true
		}
	}
	for geaendert := true; geaendert; {
		geaendert = false
		for o, sf := range fns {
			if hat[o] {
				continue
			}
			for c := range sf.rufeFrei {
				if hat[c] {
					hat[o], geaendert = true, true
				}
			}
			if mitGesperrt {
				for c := range sf.rufeGesperr {
					if hat[c] {
						hat[o], geaendert = true, true
					}
				}
			}
		}
	}
	return hat
}

// langsamStd: Aufrufe aus der Standardbibliothek, die warten oder bewusst lange rechnen.
func langsamStd(o types.Object) bool {
	if o.Pkg() == nil {
		return false
	}
	switch o.Pkg().Path() + "." + o.Name() {
	case "time.Sleep", "crypto/pbkdf2.Key", "golang.org/x/crypto/pbkdf2.Key":
		return true
	}
	return false
}

// TestFalleDatensperre: Jeder Zugriff auf die Vereinsdaten läuft unter a.st.mu. Der Race-Detektor findet nur
// Fehler auf Wegen, die ein Test auch geht; diese Prüfung sieht jeden Weg:
//   - HTTP-Handler (handle…), die ohne Sperre auf Store-Felder zugreifen oder Funktionen rufen, die das tun,
//   - »go func(){…}()« mit Zugriff ohne eigene Sperre,
//   - Funktionen, die unter gehaltener Sperre etwas aufrufen, das die Sperre selbst nimmt (Verklemmung),
//   - Warten (time.Sleep) und Passwort-Hashing unter der Sperre (friert das Programm ein).
func TestFalleDatensperre(t *testing.T) {
	q := ladeQuelltext(t)
	fns := q.sperrAnalyse()
	braucht := huelle(fns, func(_ types.Object, sf *sperrFunktion) bool { return len(sf.frei) > 0 }, false)
	nimmt := huelle(fns, func(_ types.Object, sf *sperrFunktion) bool {
		gefunden := false
		ast.Inspect(sf.decl.Body, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok && q.sperrAufruf(c) == "Lock" {
				gefunden = true
			}
			return !gefunden
		})
		return gefunden
	}, true)
	langsam := huelle(fns, func(_ types.Object, sf *sperrFunktion) bool {
		gefunden := false
		ast.Inspect(sf.decl.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if o := q.aufgerufen(c); o != nil && langsamStd(o) {
				gefunden = true
			}
			return !gefunden
		})
		return gefunden
	}, true)
	istLangsam := func(o types.Object) bool { return langsam[o] || langsamStd(o) }
	if len(langsam) == 0 {
		t.Fatal("keine Funktion mit time.Sleep oder pbkdf2 gefunden – erkennt die Prüfung die Aufrufe noch?")
	}

	var funde []string
	for o, sf := range fns {
		name := sf.decl.Name.Name
		if strings.HasPrefix(name, "handle") && braucht[o] {
			var wo []string
			for _, p := range sf.frei {
				wo = append(wo, q.stelle(p))
			}
			for c, ps := range sf.rufeFrei {
				if braucht[c] {
					wo = append(wo, c.Name()+"() in "+q.stelle(ps[0]))
				}
			}
			sort.Strings(wo)
			funde = append(funde, fmt.Sprintf("%s: %s greift ohne a.st.mu auf die Daten zu: %s", q.stelle(sf.decl.Pos()), name, strings.Join(wo, ", ")))
		}
		for _, p := range sf.goFrei {
			funde = append(funde, fmt.Sprintf("%s (%s): Goroutine greift ohne eigene Sperre auf die Daten zu", q.stelle(p), name))
		}
		for _, g := range sf.rufeGo {
			if braucht[g.fn] {
				funde = append(funde, fmt.Sprintf("%s (%s): Goroutine ruft %s() ohne eigene Sperre", q.stelle(g.p), name, g.fn.Name()))
			}
		}
		for c, ps := range sf.rufeGesperr {
			if nimmt[c] {
				funde = append(funde, fmt.Sprintf("%s (%s): ruft %s() unter gehaltener Sperre, das die Sperre selbst nimmt (Verklemmung)", q.stelle(ps[0]), name, c.Name()))
			}
			if istLangsam(c) {
				funde = append(funde, fmt.Sprintf("%s (%s): ruft %s() unter gehaltener Sperre – wartet oder hasht Passwörter", q.stelle(ps[0]), name, c.Name()))
			}
		}
		if strings.HasSuffix(name, "Locked") {
			for c, ps := range sf.rufeFrei {
				if istLangsam(c) {
					funde = append(funde, fmt.Sprintf("%s (%s): ruft %s() in einer …Locked-Funktion – wartet oder hasht Passwörter", q.stelle(ps[0]), name, c.Name()))
				}
			}
		}
	}
	meldeAlle(t, "Datensperre", funde)
}

// ---------------------------------------------------------------- Daten nach dem Freigeben der Sperre

// referenzTyp: Über einen Wert dieses Typs käme man nach dem Freigeben der Sperre noch an die gemeinsamen Daten
// (Zeiger auf Strukturen, Listen, Maps; als Feld einer kopierten Struktur nur Maps und Zeiger). Zeiger auf einfache
// Werte (*float64 in Ablesung) zählen nicht: Sie werden nie an Ort und Stelle geändert, sondern ersetzt.
func referenzTyp(t types.Type, tiefe int) bool {
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		return !einfacherWert(u.Elem())
	case *types.Slice:
		// Listen in einer kopierten Struktur (Gutschriften einer Rechnung) teilt die Kopie mit dem Original; das ist
		// sicher, solange das Programm solche Listen nur ersetzt oder anhängt, nie Elemente an Ort und Stelle ändert
		return tiefe == 0
	case *types.Map:
		return true
	case *types.Struct:
		if tiefe > 0 {
			return false
		}
		for i := 0; i < u.NumFields(); i++ {
			if referenzTyp(u.Field(i).Type(), tiefe+1) {
				return true
			}
		}
	}
	return false
}

// aliasAnalyse markiert in einem Rumpf die Variablen, die auf gemeinsame Daten zeigen: zugewiesen innerhalb der
// Bereiche aus einem Ausdruck, der selbst auf die Daten zeigt (a.st.d.X, Feld oder Element einer markierten
// Variablen, Ergebnis einer Funktion, die Daten-Referenzen zurückgibt, append davon, Struktur mit solchen Feldern).
type aliasAnalyse struct {
	q           *quelltext
	gibtZurueck map[types.Object]bool // Funktionen, deren Ergebnis auf die Daten zeigen kann
}

func (a *aliasAnalyse) markiere(body *ast.BlockStmt, bereiche [][2]token.Pos) (map[types.Object]token.Pos, func(ast.Expr) bool, func(ast.Expr) bool) {
	q := a.q
	markiert := map[types.Object]token.Pos{}
	var kette func(e ast.Expr) bool
	var zeigt func(e ast.Expr) bool
	kette = func(e ast.Expr) bool {
		switch x := e.(type) {
		case *ast.Ident:
			_, ok := markiert[q.info.Uses[x]]
			return ok
		case *ast.SelectorExpr:
			return q.feldZugriff(x) || kette(x.X)
		case *ast.IndexExpr:
			return kette(x.X)
		case *ast.SliceExpr:
			return kette(x.X)
		case *ast.StarExpr:
			return kette(x.X)
		case *ast.UnaryExpr:
			return x.Op == token.AND && kette(x.X)
		case *ast.ParenExpr:
			return kette(x.X)
		case *ast.CallExpr:
			if o := q.aufgerufen(x); o != nil && a.gibtZurueck[o] {
				return true
			}
		}
		return false
	}
	zeigt = func(e ast.Expr) bool {
		switch x := e.(type) {
		case *ast.CompositeLit:
			for _, el := range x.Elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok {
					el = kv.Value
				}
				if zeigt(el) {
					return true
				}
			}
			return false
		case *ast.CallExpr:
			if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "append" {
				// append([]T{}, quelle...) kopiert die Elemente: gefährlich nur, wenn die Elemente selbst Zeiger oder Maps sind
				if x.Ellipsis.IsValid() && len(x.Args) == 2 && !zeigt(x.Args[0]) {
					if tv, ok := q.info.Types[x]; ok {
						if sl, ok := tv.Type.Underlying().(*types.Slice); ok && !referenzTyp(sl.Elem(), 1) {
							return false
						}
					}
				}
				for _, arg := range x.Args {
					if zeigt(arg) {
						return true
					}
				}
				return false
			}
			if o := q.aufgerufen(x); o != nil && a.gibtZurueck[o] {
				return true // auch bei mehreren Ergebnissen (v, ok := viewLocked(…)); setze prüft den Typ je Variable
			}
		case *ast.ParenExpr:
			return zeigt(x.X)
		}
		tv, ok := q.info.Types[e]
		return ok && tv.Type != nil && referenzTyp(tv.Type, 0) && kette(e)
	}
	setze := func(lhs ast.Expr, p token.Pos) bool {
		id, ok := lhs.(*ast.Ident)
		if !ok || id.Name == "_" {
			return false
		}
		o := q.info.Defs[id]
		if o == nil {
			o = q.info.Uses[id]
		}
		if o == nil || !referenzTyp(o.Type(), 0) {
			return false
		}
		if _, schon := markiert[o]; schon {
			return false
		}
		markiert[o] = p
		return true
	}
	for geaendert := true; geaendert; {
		geaendert = false
		ast.Inspect(body, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncLit); ok {
				return false
			}
			if n == nil || !imBereich(bereiche, n.Pos()) {
				return true
			}
			switch x := n.(type) {
			case *ast.AssignStmt:
				for i, l := range x.Lhs {
					r := x.Rhs[0]
					if len(x.Rhs) == len(x.Lhs) {
						r = x.Rhs[i]
					}
					if zeigt(r) && setze(l, x.Pos()) {
						geaendert = true
					}
				}
			case *ast.ValueSpec:
				for i, l := range x.Names {
					if i < len(x.Values) && zeigt(x.Values[i]) && setze(l, x.Pos()) {
						geaendert = true
					}
				}
			case *ast.RangeStmt:
				if kette(x.X) {
					if x.Key != nil && setze(x.Key, x.Pos()) {
						geaendert = true
					}
					if x.Value != nil && setze(x.Value, x.Pos()) {
						geaendert = true
					}
				}
			}
			return true
		})
	}
	return markiert, zeigt, kette
}

// einfacherWert: Grundtyp oder kleine Struktur nur aus Grundtypen und Zeigern darauf (z. B. ZaehlerWechsel). Solche
// Werte ersetzt das Programm immer als Ganzes, statt sie an Ort und Stelle zu ändern.
func einfacherWert(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return true
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			ft := u.Field(i).Type()
			if p, ok := ft.Underlying().(*types.Pointer); ok {
				ft = p.Elem()
			}
			if _, ok := ft.Underlying().(*types.Basic); !ok {
				return false
			}
		}
		return true
	}
	return false
}

// neueAliasAnalyse bestimmt vorab, welche Funktionen Referenzen auf die Daten zurückgeben (ganzer Rumpf gilt als
// gesperrt, Fixpunkt über alle Funktionen).
func neueAliasAnalyse(q *quelltext) *aliasAnalyse {
	a := &aliasAnalyse{q: q, gibtZurueck: map[types.Object]bool{}}
	// 1. Welche Funktionen geben Referenzen auf die Daten zurück? (ganzer Rumpf gilt als gesperrt, Fixpunkt)
	for geaendert := true; geaendert; {
		geaendert = false
		q.funktionen(func(fd *ast.FuncDecl) {
			o := q.info.Defs[fd.Name]
			if a.gibtZurueck[o] || fd.Type.Results == nil {
				return
			}
			alles := [][2]token.Pos{{fd.Body.Pos(), fd.Body.End()}}
			_, zeigt, _ := a.markiere(fd.Body, alles)
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if _, ok := n.(*ast.FuncLit); ok {
					return false
				}
				if r, ok := n.(*ast.ReturnStmt); ok {
					for _, e := range r.Results {
						if zeigt(e) {
							a.gibtZurueck[o], geaendert = true, true
						}
					}
				}
				return true
			})
		})
	}
	return a
}

// TestFalleDatenNachSperre: Was unter a.st.mu aus den Daten geholt wird und auf die gemeinsamen Daten zeigt
// (Zeiger auf eine Rechnung, die Liste der Pächter, die Map der Ablesungen in einer yearView …), darf nach
// Unlock() nicht mehr gelesen werden – sonst liest der Handler, während ein anderer schreibt. Bei Maps beendet
// Go das Programm dann sofort (»concurrent map read and map write«). Abhilfe: unter der Sperre fertig
// rechnen oder eine echte Kopie (slices.Clone, eigene Struktur) mitnehmen.
func TestFalleDatenNachSperre(t *testing.T) {
	q := ladeQuelltext(t)
	a := neueAliasAnalyse(q)
	// 2. In jedem Rumpf mit Sperre: markierte Variablen nach Unlock()
	var funde []string
	pruefeRumpf := func(name string, body *ast.BlockStmt) {
		bereiche := q.sperrBereiche(body)
		if len(bereiche) == 0 {
			return
		}
		markiert, _, _ := a.markiere(body, bereiche)
		if len(markiert) == 0 {
			return
		}
		// harmlos sind Vergleiche mit nil, len/cap und Neuzuweisungen
		var stapel []ast.Node
		gemeldet := map[types.Object]bool{}
		ast.Inspect(body, func(n ast.Node) bool {
			if n == nil {
				stapel = stapel[:len(stapel)-1]
				return true
			}
			stapel = append(stapel, n)
			if _, ok := n.(*ast.FuncLit); ok && len(stapel) > 1 {
				stapel = stapel[:len(stapel)-1]
				return false
			}
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			o := q.info.Uses[id]
			start, ok := markiert[o]
			if !ok || id.Pos() < start || imBereich(bereiche, id.Pos()) || gemeldet[o] {
				return true
			}
			if len(stapel) >= 2 {
				switch e := stapel[len(stapel)-2].(type) {
				case *ast.BinaryExpr:
					anders := e.Y
					if e.Y == id {
						anders = e.X
					}
					if i, ok := anders.(*ast.Ident); ok && i.Name == "nil" {
						return true
					}
				case *ast.CallExpr:
					if f, ok := e.Fun.(*ast.Ident); ok && (f.Name == "len" || f.Name == "cap") {
						return true
					}
				case *ast.SelectorExpr:
					// v.ReadOnly bei einer kopierten Struktur: das Feld liegt in der Kopie
					if _, istStruktur := o.Type().Underlying().(*types.Struct); istStruktur && e.X == id {
						if tv, ok := q.info.Types[e]; ok && !referenzTyp(tv.Type, 1) {
							return true
						}
					}
				case *ast.AssignStmt:
					for _, l := range e.Lhs {
						if l == id {
							return true
						}
					}
				}
			}
			gemeldet[o] = true
			funde = append(funde, fmt.Sprintf("%s (%s): %s zeigt auf die Daten (unter der Sperre geholt) und wird nach Unlock() verwendet",
				q.stelle(id.Pos()), name, id.Name))
			return true
		})
	}
	q.funktionen(func(fd *ast.FuncDecl) {
		pruefeRumpf(fd.Name.Name, fd.Body)
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if fl, ok := n.(*ast.FuncLit); ok {
				pruefeRumpf(fd.Name.Name+" (Funktionsliteral)", fl.Body)
			}
			return true
		})
	})
	meldeAlle(t, "DatenNachSperre", funde)
}

// TestFalleProtokollVorSpeichern: Ein Eintrag ins Änderungsprotokoll (audit) muss vor dem Speichern stehen. Kommt er
// erst danach, steht er nur im Speicher und fehlt in der Datei, wenn das Programm vor dem nächsten Speichern endet.
func TestFalleProtokollVorSpeichern(t *testing.T) {
	q := ladeQuelltext(t)
	var funde []string
	pruefe := func(name string, body *ast.BlockStmt) {
		var speichern, protokoll []token.Pos
		ast.Inspect(body, func(n ast.Node) bool {
			if fl, ok := n.(*ast.FuncLit); ok && fl.Body != body {
				return false
			}
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if o := q.aufgerufen(c); o != nil {
				switch o.Name() {
				case "saveLocked", "speichernUndAntworten":
					speichern = append(speichern, c.Pos())
				case "audit":
					protokoll = append(protokoll, c.Pos())
				}
			}
			return true
		})
		if len(speichern) == 0 {
			return
		}
		letztesSpeichern := speichern[len(speichern)-1]
		for _, p := range protokoll {
			if p > speichern[0] && p > letztesSpeichern {
				funde = append(funde, fmt.Sprintf("%s (%s): audit() nach dem letzten Speichern – der Eintrag fehlt in der Datei", q.stelle(p), name))
			}
		}
	}
	q.funktionen(func(fd *ast.FuncDecl) {
		pruefe(fd.Name.Name, fd.Body)
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if fl, ok := n.(*ast.FuncLit); ok {
				pruefe(fd.Name.Name+" (Funktionsliteral)", fl.Body)
			}
			return true
		})
	})
	meldeAlle(t, "ProtokollVorSpeichern", funde)
}

// TestFalleListenInEintraegen: Einträge (Rechnung, Ausgabe, Mangel, Amt …) werden zum Lesen oft flach kopiert –
// die Kopie teilt sich dann die Listen und Maps darin (Belege, Gutschriften, Stufen, Checkliste) mit dem Original.
// Solche Listen und Maps dürfen deshalb nie an Ort und Stelle geändert werden (Element überschreiben, Eintrag
// löschen, kürzen), sondern nur neu gebaut oder hinten ergänzt. Die Behälter Data und Jahr sind ausgenommen: von
// ihnen kopiert niemand ganze Werte.
func TestFalleListenInEintraegen(t *testing.T) {
	q := ladeQuelltext(t)
	// Eintragstypen: alle benannten Strukturen, die von Data aus über Felder, Listen, Maps und Zeiger erreichbar sind
	eintrag := map[*types.TypeName]bool{}
	var besuche func(t types.Type)
	besuche = func(t types.Type) {
		switch u := t.(type) {
		case *types.Named:
			if eintrag[u.Obj()] {
				return
			}
			if _, ok := u.Underlying().(*types.Struct); ok && u.Obj().Pkg() != nil && u.Obj().Pkg().Name() == "main" {
				eintrag[u.Obj()] = true
			}
			besuche(u.Underlying())
		case *types.Pointer:
			besuche(u.Elem())
		case *types.Slice:
			besuche(u.Elem())
		case *types.Map:
			besuche(u.Elem())
		case *types.Struct:
			for i := 0; i < u.NumFields(); i++ {
				besuche(u.Field(i).Type())
			}
		}
	}
	for _, f := range q.files {
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok {
				for _, sp := range g.Specs {
					if ts, ok := sp.(*ast.TypeSpec); ok && ts.Name.Name == "Data" {
						besuche(q.info.Defs[ts.Name].Type())
					}
				}
			}
		}
	}
	if len(eintrag) < 20 {
		t.Fatalf("nur %d Eintragstypen gefunden", len(eintrag))
	}
	istEintrag := func(t types.Type) bool {
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		n, ok := t.(*types.Named)
		return ok && eintrag[n.Obj()]
	}
	behaelter := func(t types.Type) bool {
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		n, ok := t.(*types.Named)
		return ok && (n.Obj().Name() == "Data" || n.Obj().Name() == "Jahr" || n.Obj().Name() == "Store")
	}
	var funde []string
	pruefe := func(name string, body *ast.BlockStmt) {
		// eintragsFeld: Ist e ein Listen- oder Map-Feld eines Eintrags aus den Daten?
		eintragsFeld := func(e ast.Expr) (string, bool) {
			for {
				p, ok := e.(*ast.ParenExpr)
				if !ok {
					break
				}
				e = p.X
			}
			sel, ok := e.(*ast.SelectorExpr)
			if !ok {
				return "", false
			}
			tv, ok := q.info.Types[sel]
			if !ok {
				return "", false
			}
			switch tv.Type.Underlying().(type) {
			case *types.Slice, *types.Map:
			default:
				return "", false
			}
			basis, ok := q.info.Types[sel.X]
			if !ok || behaelter(basis.Type) || !istEintrag(basis.Type) {
				return "", false
			}
			return types.ExprString(sel), true
		}
		melde := func(p token.Pos, was, feld string) {
			funde = append(funde, fmt.Sprintf("%s (%s): %s %s an Ort und Stelle – neu bauen (slices.Clone/maps.Clone) statt ändern", q.stelle(p), name, was, feld))
		}
		ast.Inspect(body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncLit:
				return x.Body == body
			case *ast.AssignStmt:
				for i, l := range x.Lhs {
					// X.F[i] = …, X.F[i].G = …, X.F[k] = … (Map)
					e := l
					for {
						switch y := e.(type) {
						case *ast.SelectorExpr:
							e = y.X
							continue
						case *ast.IndexExpr:
							if f, ok := eintragsFeld(y.X); ok {
								melde(x.Pos(), "ändert", f)
							}
							e = y.X
							continue
						case *ast.ParenExpr:
							e = y.X
							continue
						}
						break
					}
					// X.F = append(X.F[:i], X.F[i+1:]...) oder X.F = X.F[:n]
					if f, ok := eintragsFeld(l); ok && len(x.Rhs) == len(x.Lhs) {
						r := x.Rhs[i]
						if c, ok := r.(*ast.CallExpr); ok {
							if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "append" && len(c.Args) > 0 {
								r = c.Args[0]
							}
						}
						if sl, ok := r.(*ast.SliceExpr); ok && types.ExprString(sl.X) == f && sl.High != nil {
							melde(x.Pos(), "kürzt oder löscht aus", f)
						}
					}
				}
			case *ast.CallExpr:
				if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "delete" && len(x.Args) == 2 {
					if f, ok := eintragsFeld(x.Args[0]); ok {
						melde(x.Pos(), "löscht aus", f)
					}
				}
			case *ast.UnaryExpr:
				// &X.F[i]: Zeiger auf ein Element, um es danach zu ändern
				if ix, ok := x.X.(*ast.IndexExpr); ok && x.Op == token.AND {
					if f, ok := eintragsFeld(ix.X); ok {
						melde(x.Pos(), "ändert (über einen Zeiger auf ein Element)", f)
					}
				}
			}
			return true
		})
	}
	q.funktionen(func(fd *ast.FuncDecl) {
		pruefe(fd.Name.Name, fd.Body)
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if fl, ok := n.(*ast.FuncLit); ok {
				pruefe(fd.Name.Name+" (Funktionsliteral)", fl.Body)
			}
			return true
		})
	})
	meldeAlle(t, "ListenInEintraegen", funde)
}
