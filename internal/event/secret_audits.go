package event

import (
	"github.com/SivanCola/deepzora/internal/evidence"
	"github.com/SivanCola/deepzora/internal/secrets"
)

func (s *SecretSink) projectAudit() *secrets.Mask {
	return secrets.MaskerFor(s.policy)
}

func (s *SecretSink) RuntimeStateChanged(snapshot RuntimeStateSnapshot) {
	PublishRuntimeState(s.Inner, secrets.ProjectWithMask(snapshot, s.projectAudit()))
}
func (s *SecretSink) RecordAnchorSafetyAudit(a AnchorSafetyAudit) {
	RecordAnchorSafetyAudit(s.Inner, secrets.ProjectWithMask(a, s.projectAudit()))
}
func (s *SecretSink) RecordContractShadow(a ContractShadowAudit) {
	RecordContractShadow(s.Inner, secrets.ProjectWithMask(a, s.projectAudit()))
}
func (s *SecretSink) RecordMemoryRecall(a MemoryRecallAudit) {
	RecordMemoryRecall(s.Inner, secrets.ProjectWithMask(a, s.projectAudit()))
}
func (s *SecretSink) RecordDelegationAdmission(a DelegationAdmissionAudit) {
	RecordDelegationAdmission(s.Inner, secrets.ProjectWithMask(a, s.projectAudit()))
}
func (s *SecretSink) RecordOutcomeProgress(a evidence.OutcomeSample) {
	RecordOutcomeProgress(s.Inner, secrets.ProjectWithMask(a, s.projectAudit()))
}
func (s *SecretSink) RecordProtocolRecovery(a ProtocolRecoveryAudit) {
	RecordProtocolRecovery(s.Inner, secrets.ProjectWithMask(a, s.projectAudit()))
}
func (s *SecretSink) RecordDelegationAudit(a evidence.DelegationAudit) {
	RecordDelegationAudit(s.Inner, secrets.ProjectWithMask(a, s.projectAudit()))
}
func (s *SecretSink) RecordWorkspaceMutation(a WorkspaceMutation) {
	RecordWorkspaceMutation(s.Inner, secrets.ProjectWithMask(a, s.projectAudit()))
}
func (s *SecretSink) RecordRunBudget(a RunBudgetSample) {
	RecordRunBudget(s.Inner, secrets.ProjectWithMask(a, s.projectAudit()))
}
func (s *SecretSink) RecordSubagentLifecycle(a SubagentLifecycleInfo) {
	RecordSubagentLifecycle(s.Inner, secrets.ProjectWithMask(a, s.projectAudit()))
}
