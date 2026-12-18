package provider

import "testing"

func TestInstanceRegistriesAreIsolated(t *testing.T) {
	kind := "instance-registry-isolation-test"
	a := NewRegistry()
	b := NewRegistry()
	a.Register(kind, func(Config) (Provider, error) { return namedProvider("a"), nil })
	b.Register(kind, func(Config) (Provider, error) { return namedProvider("b"), nil })
	pa, err := a.New(kind, Config{})
	if err != nil || pa.Name() != "a" {
		t.Fatalf("registry A = %v, %v", pa, err)
	}
	pb, err := b.New(kind, Config{})
	if err != nil || pb.Name() != "b" {
		t.Fatalf("registry B = %v, %v", pb, err)
	}
	if _, err := New(kind, Config{}); err == nil {
		t.Fatal("instance registry leaked into the process-wide registry")
	}
	clone := a.Clone()
	clone.Register("clone-only-kind", func(Config) (Provider, error) { return namedProvider("c"), nil })
	if _, err := a.New("clone-only-kind", Config{}); err == nil {
		t.Fatal("clone mutation leaked into the source registry")
	}
	if _, err := b.New("missing-kind", Config{}); err == nil {
		t.Fatal("missing kind resolved")
	}
}
