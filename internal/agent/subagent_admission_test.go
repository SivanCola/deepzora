package agent

import (
	"testing"

	"github.com/SivanCola/deepzora/internal/tool"
)

func TestDerivedSubagentRegistriesInheritParentAdmission(t *testing.T) {
	parent := tool.NewRegistry()
	parent.SetAdmission(func(name string) bool { return name == "read_file" })
	parent.Add(&recordingTool{name: "read_file", readOnly: true})
	parent.Add(&recordingTool{name: "bash"})

	for _, derived := range []*tool.Registry{
		FilterRegistry(parent, nil),
		FilterReadOnlyRegistry(parent),
		PlannerToolRegistry(parent),
		plannerExecutionRegistry(parent),
		strictReadOnlyExecutionRegistry(parent),
	} {
		if _, ok := derived.Get("read_file"); !ok {
			t.Fatal("derived registry lost an admitted parent tool")
		}
		derived.Add(&recordingTool{name: "bash"})
		if _, ok := derived.Get("bash"); ok {
			t.Fatal("derived registry admitted a tool refused by the parent instance")
		}
		if derived.Admitted("write_file") {
			t.Fatal("derived registry does not carry the parent admission predicate")
		}
	}
	planner := PlannerToolRegistry(parent)
	if _, ok := planner.Get("submit_plan"); !ok {
		t.Fatal("planner registry lost the submit_plan exit channel under a restricted parent")
	}
	planner.Add(&recordingTool{name: "bash"})
	if _, ok := planner.Get("bash"); ok {
		t.Fatal("planner registry admitted a tool refused by the parent instance")
	}
}
