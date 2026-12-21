package agent

import (
	"strings"

	"github.com/SivanCola/deepzora/internal/tool"
)

// ask is deliberately absent: a planner that needs a user-owned decision asks
// for it with the real tool, so the answer shapes the plan instead of being
// stapled onto a finished one.
var plannerNonResearchTools = []string{
	"job_output",
	"slash_command",
	"todo_write",
}

// PlannerToolRegistry returns read-only research tools, submit_plan, and an
// isolated use_capability proxy. Direct MCP schemas and selected workflow tools
// stay hidden. submit_plan is added only here, so the planner gaining a
// structured exit leaves the executor's cache-stable tool prefix untouched.
func PlannerToolRegistry(parent *tool.Registry) *tool.Registry {
	exclude := append(SubagentMetaTools(), plannerNonResearchTools...)
	base := FilterReadOnlyRegistry(parent, exclude...)
	sub := tool.NewRegistry()
	if parent != nil {
		if admit := parent.Admission(); admit != nil {
			// keep inheriting the parent ceiling, but the planner's only exit
			// channel stays available even when a restricted preset lists only
			// research tools.
			sub.SetAdmission(func(name string) bool {
				return name == "submit_plan" || admit(name)
			})
		}
	}
	sub.Add(NewSubmitPlanTool())
	if base != nil {
		for _, name := range base.Names() {
			if name == "use_capability" || strings.HasPrefix(name, tool.MCPNamePrefix) {
				continue
			}
			if tl, ok := base.Get(name); ok {
				sub.Add(tl)
			}
		}
	}
	if parent != nil {
		if tl, ok := parent.Get("use_capability"); ok {
			if cloned := cloneCapabilityFrontend(tl); cloned != nil {
				sub.Add(cloned)
			}
		}
	}
	return sub
}
