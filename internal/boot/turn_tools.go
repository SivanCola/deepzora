package boot

import (
	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/tool"
)

func registerInteractiveAgentTools(reg *tool.Registry) {
	reg.Add(agent.NewAskTool())
}
