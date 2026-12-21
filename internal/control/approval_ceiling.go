package control

// stricterApproval never widens a restriction. Missing values impose no cap;
// invalid persisted values normalize to read-only.
func stricterApproval(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	if permissionPresetRank(b) < permissionPresetRank(a) {
		return normalizeToolApprovalMode(b)
	}
	return normalizeToolApprovalMode(a)
}

func (a *approvalManager) effectiveModeLocked() string {
	return stricterApproval(normalizeToolApprovalMode(a.toolApprovalMode), a.turnCeiling)
}

func (a *approvalManager) readOnlyCeilingLocked() bool {
	return a.turnCeiling != "" && a.effectiveModeLocked() == ToolApprovalReadOnly
}

func (a *approvalManager) persistentMode() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return normalizeToolApprovalMode(a.toolApprovalMode)
}

func (c *Controller) effectiveApprovalMode() string { return c.approval.mode() }
