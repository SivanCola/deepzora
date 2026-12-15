package service

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestAcceptedComposerReceiptDropsPrivateRequestAndDraft(t *testing.T) {
	a, ref := lifecycleFixture(t)
	t.Cleanup(func() { _ = a.sessionUIStore().Close() })
	ctx := t.Context()
	marker := "accepted-composer-marker-" + strings.Repeat("Z", 8000)
	draft, err := a.SaveSessionComposerState(SessionComposerSaveRequest{
		Ref: ref, ExpectedRevision: "0", ContentVersion: 1,
		ContentJSON: `{"text":"` + marker + `"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := `{"kind":"turn","submit":"` + marker + `"}`
	pending, err := a.BeginSessionComposerSubmission(ref, draft.Revision, "accepted-receipt", request)
	if err != nil {
		t.Fatal(err)
	}
	receiptKey := composerRecordKey(ref) + "/accepted-receipt"
	raw, err := a.sessionUIStore().Get(ctx, "submission", receiptKey)
	if err != nil || !bytes.Contains(raw.Payload, []byte(marker)) {
		t.Fatalf("pending receipt lost its recoverable request: %v", err)
	}
	if len(raw.Payload) < len(marker)*2 {
		t.Fatalf("pending receipt fixture too small: %d", len(raw.Payload))
	}
	if _, err := a.CompleteSessionComposerSubmission(ref, "accepted-receipt", "unknown"); err != nil {
		t.Fatal(err)
	}
	raw, err = a.sessionUIStore().Get(ctx, "submission", receiptKey)
	if err != nil || !bytes.Contains(raw.Payload, []byte(marker)) {
		t.Fatalf("unknown receipt lost its recoverable request: %v", err)
	}
	settled, err := a.CompleteSessionComposerSubmission(ref, "accepted-receipt", "accepted")
	if err != nil || settled.ContentJSON != "{}" || settled.SubmissionID != "" {
		t.Fatalf("settled composer = %+v %v", settled, err)
	}
	raw, err = a.sessionUIStore().Get(ctx, "submission", receiptKey)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw.Payload, []byte(marker)) || bytes.Contains(raw.Payload, []byte(`"submissionRequest"`)) {
		t.Fatalf("accepted receipt retained private payload: %s", raw.Payload)
	}
	if len(raw.Payload) > 1024 {
		t.Fatalf("accepted receipt payload = %d bytes, want compact identity", len(raw.Payload))
	}
	var receipt SessionComposerState
	if err := json.Unmarshal(raw.Payload, &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.SubmissionPhase != "accepted" || receipt.ContentJSON != "{}" || receipt.SubmissionRequest != "" ||
		receipt.SubmissionID != pending.SubmissionID || receipt.SubmissionFingerprint != pending.SubmissionFingerprint ||
		receipt.SubmissionRevision != pending.SubmissionRevision {
		t.Fatalf("compacted receipt = %+v", receipt)
	}

	next, err := a.SaveSessionComposerState(SessionComposerSaveRequest{
		Ref: ref, ExpectedRevision: settled.Revision, ContentVersion: 1, ContentJSON: `{"text":"next draft"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.BeginSessionComposerSubmission(ref, next.Revision, "accepted-receipt", `{"submit":"reused"}`); err == nil {
		t.Fatal("compacted receipt identity became reusable")
	}
}

func TestLegacyAcceptedReceiptsCompactWithoutTouchingPendingRecords(t *testing.T) {
	a, ref := lifecycleFixture(t)
	t.Cleanup(func() { _ = a.sessionUIStore().Close() })
	ctx := t.Context()
	ui := a.sessionUIStore()
	key := composerRecordKey(ref)
	marker := strings.Repeat("legacy-accepted-body-", 2048)
	legacy := SessionComposerState{
		Ref: ref, Revision: "3", ContentJSON: `{"text":"` + marker + `"}`, ContentVersion: 1,
		Baseline: "baseline", SubmissionID: "legacy-accepted", SubmissionPhase: "accepted",
		SubmissionRequest: `{"submit":"` + marker + `"}`, SubmissionFingerprint: "legacy-fingerprint",
		SubmissionRevision: "3",
	}
	legacyBody, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	pending := legacy
	pending.SubmissionID, pending.SubmissionPhase = "legacy-pending", "pending"
	pendingBody, err := json.Marshal(pending)
	if err != nil {
		t.Fatal(err)
	}
	for k, body := range map[string]json.RawMessage{
		key + "/legacy-accepted": legacyBody,
		key + "/legacy-pending":  pendingBody,
	} {
		if _, err := ui.Save(ctx, "submission", k, "0", body); err != nil {
			t.Fatal(err)
		}
	}
	changed, err := ui.CompactAcceptedReceipts(ctx)
	if err != nil || changed != 1 {
		t.Fatalf("legacy compaction = %d, %v", changed, err)
	}
	accepted, err := ui.Get(ctx, "submission", key+"/legacy-accepted")
	if err != nil || accepted.Revision != "1" || bytes.Contains(accepted.Payload, []byte(marker)) {
		t.Fatalf("legacy accepted receipt = %+v %v", accepted, err)
	}
	var decoded SessionComposerState
	if err := json.Unmarshal(accepted.Payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.SubmissionPhase != "accepted" || decoded.ContentJSON != "{}" || decoded.SubmissionRequest != "" ||
		decoded.SubmissionID != "legacy-accepted" || decoded.SubmissionFingerprint != "legacy-fingerprint" {
		t.Fatalf("legacy accepted identity = %+v", decoded)
	}
	unsettled, err := ui.Get(ctx, "submission", key+"/legacy-pending")
	if err != nil || !bytes.Contains(unsettled.Payload, []byte(marker)) || unsettled.Revision != "1" {
		t.Fatalf("pending legacy receipt changed: %s %v", unsettled.Payload, err)
	}
	if _, err := a.sessionUIStore().Save(ctx, "submission", key+"/legacy-accepted", accepted.Revision, []byte(`"future"`)); err != nil {
		t.Fatalf("compacted receipt revision no longer writable: %v", err)
	}
}
