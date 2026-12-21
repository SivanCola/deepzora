package builtin

import "testing"

func TestWorkspaceExplicitEmptySelection(t *testing.T) {
	dir := t.TempDir()
	if got := (Workspace{Dir: dir, ExplicitEmpty: true}).Tools(); len(got) != 0 {
		t.Fatalf("explicit empty selection returned %d tools: %v", len(got), toolNames(got))
	}
	if got := (Workspace{Dir: dir, ExplicitEmpty: true}).Tools("read_file"); len(got) != 1 || got[0].Name() != "read_file" {
		t.Fatalf("explicit selection with a name returned %v", toolNames(got))
	}
	if got := (Workspace{Dir: dir}).Tools(); len(got) == 0 {
		t.Fatal("zero-value legacy selection must still mean all builtins")
	}
}
