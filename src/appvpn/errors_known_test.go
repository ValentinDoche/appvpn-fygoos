package appvpn

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// notKnownErrors are the errors that are not in knownErrors, and why. Those of a
// file (fileError) all have one row.
var notKnownErrors = map[string]string{
	"errLoginRefused":   "wraps ErrBadCredentials",
	"errSettingsGone":   "wraps ErrConfigUnreadable",
	"errNewerConfig":    "comes with ErrConfigUnreadable",
	"ErrInvalidOpenVPN": "comes with a fileError",
	"errClientEnded":    "comes with errNoHandshake or errTunnelLost, see openVPNError",
	"errClientBroken":   "the general sentence is meant",
	"errNotFromFygoOS":  "its text is the sentence, and it has no class",
	"errStateTooOld":    "never shown: a read without an answer, for the window",
	"errStale":          "never shown: another attempt took over",
	"errNoAppUser":      "never shown: the app is not listed",
	"errBootTimeout":    "of appvpn -boot only",
	"errNotAFile":       "of the log file only",
}

func TestEveryErrorOfThePackageIsInTheTableOrSaysWhyNot(t *testing.T) {
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	named := regexp.MustCompile(`^[eE]rr[A-Z]`)
	declared, inTable := map[string]bool{}, map[string]bool{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			switch d := d.(type) {
			case *ast.GenDecl:
				if d.Tok != token.VAR {
					continue
				}
				for _, spec := range d.Specs {
					spec := spec.(*ast.ValueSpec)
					for i, name := range spec.Names {
						if i < len(spec.Values) && makesFileError(spec.Values[i]) {
							continue
						}
						if named.MatchString(name.Name) {
							declared[name.Name] = true
						} else if i < len(spec.Values) && makesError(spec.Values[i]) {
							t.Errorf("%s: %s is an error, its name must say so", path, name.Name)
						}
					}
				}
			case *ast.FuncDecl:
				if d.Name.Name != "knownErrors" {
					continue
				}
				ast.Inspect(d, func(n ast.Node) bool {
					if id, ok := n.(*ast.Ident); ok && named.MatchString(id.Name) {
						inTable[id.Name] = true
					}
					return true
				})
			}
		}
	}
	if len(declared) < 40 || len(inTable) < 30 {
		t.Fatalf("%d errors found, %d in the table: this test does not read them any more", len(declared), len(inTable))
	}
	for name := range declared {
		if _, why := notKnownErrors[name]; inTable[name] == why {
			t.Errorf("%s: in the table %t, in notKnownErrors %t, want one of them", name, inTable[name], why)
		}
	}
	for name := range notKnownErrors {
		if !declared[name] {
			t.Errorf("%s does not exist any more", name)
		}
	}
}

// makesError: v is errors.New(...) or fmt.Errorf(...).
func makesError(v ast.Expr) bool {
	call, ok := v.(*ast.CallExpr)
	if !ok {
		return false
	}
	f, ok := call.Fun.(*ast.SelectorExpr)
	return ok && (f.Sel.Name == "New" || f.Sel.Name == "Errorf")
}

// makesFileError: v is &fileError{...} or newOpenVPNError(...).
func makesFileError(v ast.Expr) bool {
	switch v := v.(type) {
	case *ast.UnaryExpr:
		lit, ok := v.X.(*ast.CompositeLit)
		if !ok {
			return false
		}
		id, ok := lit.Type.(*ast.Ident)
		return ok && id.Name == "fileError"
	case *ast.CallExpr:
		id, ok := v.Fun.(*ast.Ident)
		return ok && id.Name == "newOpenVPNError"
	}
	return false
}

func TestNoRowOfTheErrorsHidesTheCodeOfALaterOne(t *testing.T) {
	seen := map[error]bool{}
	for _, k := range knownErrors() {
		if seen[k.is] {
			t.Errorf("%v has two rows", k.is)
		}
		seen[k.is] = true
		if k.is == nil || k.code == "" {
			continue
		}
		want := k.code
		if want == noCode {
			want = ""
		}
		if got := errorCode(k.is); got != want {
			t.Errorf("%v: code %q, want %q", k.is, got, want)
		}
	}
}
