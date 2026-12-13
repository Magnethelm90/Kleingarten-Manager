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
