package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// removedOptionName is the registration option this package no longer exports.
// It is split so the source tree does not contain the old name.
func removedOptionName() string { return "With" + "Service" }

func TestOptionAddRegistersBeforeLaterAdd(t *testing.T) {
	t.Parallel()
	b := &book{}
	a := New(WithoutSignals(), WithLogger(quiet()), func(a *App) {
		a.Add(&gate{name: "A", book: b})
	})
	a.Add(&gate{name: "B", book: b})

	runUntilStopped(t, a)
	want := []string{"start A", "start B", "stop B", "stop A"}
	if got := b.list(); !slices.Equal(got, want) {
		t.Fatalf("events %#v, want %#v", got, want)
	}
}

func TestOptionsRegisterInArgumentOrder(t *testing.T) {
	t.Parallel()
	b := &book{}
	opt := func(name string) Option {
		return func(a *App) {
			a.Add(&gate{name: name, book: b})
		}
	}
	a := New(WithoutSignals(), WithLogger(quiet()), opt("A"), opt("B"))

	runUntilStopped(t, a)
	want := []string{"start A", "start B", "stop B", "stop A"}
	if got := b.list(); !slices.Equal(got, want) {
		t.Fatalf("events %#v, want %#v", got, want)
	}
}

func TestOptionRegistersServiceAndHooks(t *testing.T) {
	t.Parallel()
	b := &book{}
	a := New(WithoutSignals(), WithLogger(quiet()), func(a *App) {
		a.Add(&gate{name: "svc", book: b})
		a.BeforeStart(func(context.Context) error {
			b.add("h1")
			return nil
		})
		a.AfterStop(func(context.Context) error {
			b.add("h2")
			return nil
		})
	})

	runUntilStopped(t, a)
	// One entry for each call, in lifecycle order: h1, Start, Stop, h2.
	want := []string{"h1", "start svc", "stop svc", "h2"}
	if got := b.list(); !slices.Equal(got, want) {
		t.Fatalf("events %#v, want %#v", got, want)
	}
}

func TestOptionAddNilFailsBeforeStart(t *testing.T) {
	t.Parallel()
	b := &book{}
	a := New(WithoutSignals(), WithLogger(quiet()), func(a *App) {
		a.Add(nil)
	})
	a.Add(&gate{name: "later", book: b})

	err := a.Run(context.Background())
	if err == nil {
		t.Fatal("Run returned nil, want an error")
	}
	if !strings.Contains(err.Error(), "nil service") {
		t.Fatalf("Run error %v, want a nil service error", err)
	}
	if got := b.list(); len(got) != 0 {
		t.Fatalf("Start called: %#v", got)
	}
}

func TestRemovedOptionIsUndeclared(t *testing.T) {
	t.Parallel()
	name := removedOptionName()
	out, err := goDoc(t, modulePath(t)+"/app."+name)
	if err == nil {
		t.Fatalf("go doc %s succeeded:\n%s", name, out)
	}
}

func TestOptionDocDescribesEnableAdd(t *testing.T) {
	t.Parallel()
	doc, err := goDoc(t, modulePath(t)+"/app.Option")
	if err != nil {
		t.Fatalf("go doc Option: %v\n%s", err, doc)
	}
	if !strings.Contains(doc, "Enable") || !strings.Contains(doc, "calls Add") {
		t.Fatalf("Option doc does not describe Enable calling Add:\n%s", doc)
	}
}

func TestAddDocDescribesOptionRegistrationOrder(t *testing.T) {
	t.Parallel()
	doc, err := goDoc(t, modulePath(t)+"/app.App.Add")
	if err != nil {
		t.Fatalf("go doc App.Add: %v\n%s", err, doc)
	}
	if !strings.Contains(doc, "come before any service added later") {
		t.Fatalf("Add doc does not describe option order:\n%s", doc)
	}
}

func TestRemovedOptionFailsToCompile(t *testing.T) {
	t.Parallel()
	name := removedOptionName()
	src := `package main

import (
	"context"

	"MOD/app"
)

type svc struct{}

func (svc) Start(context.Context) error { return nil }
func (svc) Stop(context.Context) error  { return nil }

func main() {
	_ = app.` + name + `(svc{})
}
`
	out, err := buildSnippet(t, src)
	if err == nil {
		t.Fatalf("program calling %s compiled", name)
	}
	if !strings.Contains(out, "undefined") || !strings.Contains(out, name) {
		t.Fatalf("build error %v\n%s", err, out)
	}
}

func TestNoRemovedOptionMentions(t *testing.T) {
	t.Parallel()
	needle := []byte(removedOptionName())
	root := moduleRoot(t)
	var hits []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".go", ".md":
		default:
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(body, needle) {
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				rel = path
			}
			hits = append(hits, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("found %s in %s", needle, strings.Join(hits, ", "))
	}
}

func runUntilStopped(t *testing.T, a *App) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errc := make(chan error, 1)
	go func() { errc <- a.Run(ctx) }()
	waitFor(t, a, StateRunning)
	cancel()
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
}
