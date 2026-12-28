// Package archtest checks that Betty's packages respect its layers; see
// docs/ARCHITECTURE.md.
package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/vladcuciureanu/betty"

type layer string

const (
	domainLayer       layer = "domain"
	appLayer          layer = "application"
	infraLayer        layer = "infrastructure"
	presentationLayer layer = "presentation"
	sdkLayer          layer = "driver SDK"
	rootLayer         layer = "composition root"
	toolLayer         layer = "tool"
)

// layerOf classifies a package by its path relative to the module.
func layerOf(path string) (layer, bool) {
	switch {
	case path == "internal/domain":
		return domainLayer, true
	case path == "internal/app":
		return appLayer, true
	case strings.HasPrefix(path, "internal/infra/"):
		return infraLayer, true
	case strings.HasPrefix(path, "internal/presentation/"):
		return presentationLayer, true
	case path == "driver":
		return sdkLayer, true
	case path == "cmd/bt":
		return rootLayer, true
	case strings.HasPrefix(path, "cmd/"), strings.HasPrefix(path, "e2e/"), path == "internal/archtest":
		// Drivers, installers and test helpers sit outside Betty's layers.
		return toolLayer, true
	}
	return "", false
}

// allowed lists the layers each layer may import, besides itself.
var allowed = map[layer][]layer{
	domainLayer:       nil,
	appLayer:          {domainLayer},
	infraLayer:        {appLayer, domainLayer, sdkLayer},
	presentationLayer: {appLayer, domainLayer},
	sdkLayer:          nil,
	rootLayer:         {domainLayer, appLayer, infraLayer, presentationLayer, sdkLayer},
	toolLayer:         {sdkLayer},
}

// pending lists packages not yet moved into their layer. It only shrinks.
var pending = map[string]bool{}

func TestEveryPackageRespectsItsLayer(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	imports, _ := packageImports(t, root)
	for pkg := range pending {
		if _, ok := imports[pkg]; !ok {
			t.Errorf("%s no longer exists; remove it from pending", pkg)
		}
	}
	for pkg, deps := range imports {
		if pending[pkg] {
			continue
		}
		from, ok := layerOf(pkg)
		if !ok {
			t.Errorf("%s belongs to no layer; place it under internal/domain, internal/app, internal/infra or internal/presentation", pkg)
			continue
		}
		for _, dep := range deps {
			to, ok := layerOf(dep)
			if !ok {
				continue // reported for the package itself
			}
			// Infrastructure packages may use each other; domain and the
			// application are single packages.
			if to == from && from != toolLayer {
				continue
			}
			if !slices.Contains(allowed[from], to) {
				t.Errorf("%s (%s) imports %s (%s)", pkg, from, dep, to)
			}
		}
	}
}

// pure lists the layers that must stay free of operating systems: they may
// import only the standard library, and not the parts of it that reach the
// OS or bypass Go's safety.
var pure = []layer{domainLayer, appLayer}

// impure lists standard library packages pure layers must not import.
var impure = []string{"os", "os/exec", "os/signal", "syscall", "unsafe", "net", "plugin", "C"}

func TestDomainAndApplicationUseOnlyThePortableStandardLibrary(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	_, external := packageImports(t, root)
	for pkg, deps := range external {
		from, ok := layerOf(pkg)
		if !ok || !slices.Contains(pure, from) {
			continue
		}
		for _, dep := range deps {
			if first, _, _ := strings.Cut(dep, "/"); strings.Contains(first, ".") {
				t.Errorf("%s (%s) imports %s, which is not the standard library", pkg, from, dep)
			} else if slices.Contains(impure, dep) {
				t.Errorf("%s (%s) imports %s, which reaches the operating system", pkg, from, dep)
			}
		}
	}
}

// packageImports maps each package directory under root, relative to root,
// to the module packages its non-test files import, and to every other
// package they import, across every platform.
func packageImports(t *testing.T, root string) (internal, external map[string][]string) {
	t.Helper()
	out := map[string][]string{}
	external = map[string][]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		dir, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		dir = filepath.ToSlash(dir)
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly|parser.ParseComments)
		if err != nil {
			return err
		}
		if isIgnored(file.Comments) {
			return nil
		}
		if _, seen := out[dir]; !seen {
			out[dir] = nil
		}
		for _, spec := range file.Imports {
			imported, _ := strconv.Unquote(spec.Path.Value)
			if rel, ok := strings.CutPrefix(imported, module+"/"); ok {
				if !slices.Contains(out[dir], rel) {
					out[dir] = append(out[dir], rel)
				}
			} else if !slices.Contains(external[dir], imported) {
				external[dir] = append(external[dir], imported)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("%s is not the module root: %v", root, err)
	}
	return out, external
}

// isIgnored reports whether a file is excluded from every build.
func isIgnored(comments []*ast.CommentGroup) bool {
	for _, group := range comments {
		for _, comment := range group.List {
			if constraint, ok := strings.CutPrefix(comment.Text, "//go:build "); ok && strings.TrimSpace(constraint) == "ignore" {
				return true
			}
		}
	}
	return false
}
