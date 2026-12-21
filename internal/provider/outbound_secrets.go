package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/SivanCola/deepzora/internal/secrets"
	"slices"
)

// SignedProjection is supplied only by the original protocol adapter. Generic
// extension and broker receivers are never entitled to opaque signed bytes.
type SignedProjection struct {
	Reasoning, ToolCalls bool
	Items                []string
}

var ErrSecretSignedReplay = errors.New("secret masking changed signed replay content; start a new conversation instead of replaying its invalid proof")

func CheckSecretSignedReplay(req Request) error {
	return CheckSecretSignedReplayContext(context.Background(), req)
}

// CheckSecretSignedReplayContext checks the secret boundary for the instance
// policy carried by ctx before rejecting an invalidated signed replay.
func CheckSecretSignedReplayContext(ctx context.Context, req Request) error {
	policy := secrets.PolicyFromContext(ctx)
	_ = secrets.MaskerFor(policy)
	if err := secrets.BoundaryErrorFor(policy); err != nil {
		return err
	}
	for _, message := range req.Messages {
		if message.SecretReplayInvalidated {
			return ErrSecretSignedReplay
		}
	}
	return nil
}

func MaskOutbound(req Request, keep SignedProjection) Request {
	return MaskOutboundWithPolicy(req, keep, nil)
}

// MaskOutboundContext uses the instance secret policy carried by ctx, so a
// sibling engine's secrets never leak into this instance's outbound mask.
func MaskOutboundContext(ctx context.Context, req Request, keep SignedProjection) Request {
	return MaskOutboundWithPolicy(req, keep, secrets.PolicyFromContext(ctx))
}

func MaskOutboundWithPolicy(req Request, keep SignedProjection, policy *secrets.Policy) Request {
	m := secrets.MaskerFor(policy)
	if m == nil {
		return req
	}
	req.Messages = maskOutboundMessages(m, req.Messages, keep)
	if len(req.Tools) > 0 {
		req.Tools = slices.Clone(req.Tools)
		for i := range req.Tools {
			req.Tools[i].Description = m.String(req.Tools[i].Description)
			req.Tools[i].Parameters = m.JSON(req.Tools[i].Parameters)
		}
	}
	return req
}
func MaskMessages(messages []Message, keep SignedProjection) []Message {
	return maskOutboundMessages(secrets.Masker(), messages, keep)
}

func MaskMessagesWithPolicy(messages []Message, keep SignedProjection, policy *secrets.Policy) []Message {
	return maskOutboundMessages(secrets.MaskerFor(policy), messages, keep)
}

func MaskMessagesWithMask(messages []Message, keep SignedProjection, mask *secrets.Mask) []Message {
	return maskOutboundMessages(mask, messages, keep)
}
func maskOutboundMessages(m *secrets.Mask, messages []Message, keep SignedProjection) []Message {
	if m == nil {
		return messages
	}
	out := slices.Clone(messages)
	for i := range out {
		msg := &out[i]
		msg.Content = m.String(msg.Content)
		msg.RawContent = m.String(msg.RawContent)
		msg.Original = m.String(msg.Original)
		maskMessageImages(m, msg)
		if !keep.Reasoning || msg.ReasoningSignature == "" {
			masked := m.String(msg.ReasoningContent)
			signature := m.String(msg.ReasoningSignature)
			if msg.ReasoningSignature != "" && (masked != msg.ReasoningContent || signature != msg.ReasoningSignature) {
				msg.SecretReplayInvalidated = true
			}
			msg.ReasoningContent = masked
			msg.ReasoningSignature = signature
		}
		if len(msg.ThinkingBlocks) > 0 {
			msg.ThinkingBlocks = slices.Clone(msg.ThinkingBlocks)
			for j := range msg.ThinkingBlocks {
				b := &msg.ThinkingBlocks[j]
				proof := b.Signature != "" || b.Type == "redacted_thinking" && b.Data != ""
				if !keep.Reasoning || !proof {
					original := *b
					b.Thinking = m.String(b.Thinking)
					b.Data = m.String(b.Data)
					b.Signature = m.String(b.Signature)
					if proof && *b != original {
						msg.SecretReplayInvalidated = true
					}
				}
			}
		}
		if len(msg.ToolCalls) > 0 {
			msg.ToolCalls = slices.Clone(msg.ToolCalls)
			for j := range msg.ToolCalls {
				call := &msg.ToolCalls[j]
				if !keep.ToolCalls || call.ThoughtSignature == "" {
					masked := string(m.JSON(json.RawMessage(call.Arguments)))
					signature := m.String(call.ThoughtSignature)
					if call.ThoughtSignature != "" && (masked != call.Arguments || signature != call.ThoughtSignature) {
						msg.SecretReplayInvalidated = true
					}
					call.Arguments = masked
					call.ThoughtSignature = signature
				}
			}
		}
		if len(msg.ResponsesItems) > 0 {
			msg.ResponsesItems = slices.Clone(msg.ResponsesItems)
			for j, item := range msg.ResponsesItems {
				var head struct {
					Type string `json:"type"`
				}
				_ = json.Unmarshal(item, &head)
				if !slices.Contains(keep.Items, head.Type) {
					msg.ResponsesItems[j] = m.JSON(item)
					if head.Type == "reasoning" && !bytes.Equal(msg.ResponsesItems[j], item) {
						msg.SecretReplayInvalidated = true
					}
				}
			}
		}
		if len(msg.ServerSearch) > 0 {
			msg.ServerSearch = secrets.ProjectWithMask(msg.ServerSearch, m)
		}
	}
	return out
}

func maskMessageImages(m *secrets.Mask, msg *Message) {
	if len(msg.Images) > 0 {
		msg.Images = slices.Clone(msg.Images)
		for j, locator := range msg.Images {
			msg.Images[j] = maskImageLocator(m, locator)
		}
	}
	if len(msg.ImageInputs) > 0 {
		msg.ImageInputs = CloneImageInputs(msg.ImageInputs)
		for j := range msg.ImageInputs {
			input := &msg.ImageInputs[j]
			input.URL = maskImageLocator(m, input.URL)
			input.FilesID = m.String(input.FilesID)
			if input.Attachment != nil {
				input.Attachment.DisplayName = m.String(input.Attachment.DisplayName)
			}
		}
	}
}

// Inline image bytes are encoded binary content, not textual locators. Exact
// substring masking there would corrupt unrelated images (especially for PINs).
func maskImageLocator(m *secrets.Mask, locator string) string {
	if _, _, ok := ParseImageDataURL(locator); ok {
		return locator
	}
	return m.String(locator)
}
