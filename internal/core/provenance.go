package core

import (
	"encoding/json"
	"time"
)

// Provenance binds a stored claim to the originating agent, session, tool call,
// prompt digest, and external source URL for end-to-end auditability.
type Provenance struct {
	AgentID      string     `json:"agent_id,omitempty"`
	SessionID    string     `json:"session_id,omitempty"`
	ToolCallID   string     `json:"tool_call_id,omitempty"`
	PromptSHA256 string     `json:"prompt_sha256,omitempty"`
	SourceURL    string     `json:"source_url,omitempty"`
	CapturedAt   *time.Time `json:"captured_at,omitempty"`
	DocumentID   string     `json:"document_id,omitempty"`
	ChunkIndex   int        `json:"chunk_index,omitempty"`
	StartOffset  int        `json:"start_offset,omitempty"`
	EndOffset    int        `json:"end_offset,omitempty"`
	Page         int        `json:"page,omitempty"`
	Section      string     `json:"section,omitempty"`
}

// IsZero reports whether no provenance fields are populated.
func (p *Provenance) IsZero() bool {
	if p == nil {
		return true
	}
	return p.AgentID == "" &&
		p.SessionID == "" &&
		p.ToolCallID == "" &&
		p.PromptSHA256 == "" &&
		p.SourceURL == "" &&
		p.DocumentID == "" &&
		p.ChunkIndex == 0 &&
		p.StartOffset == 0 &&
		p.EndOffset == 0 &&
		p.Page == 0 &&
		p.Section == "" &&
		(p.CapturedAt == nil || p.CapturedAt.IsZero())
}

// ApplyProvenance stores p under props["provenance"] as a JSON-friendly map.
func ApplyProvenance(props map[string]any, p *Provenance) map[string]any {
	if p == nil || p.IsZero() {
		return props
	}
	if props == nil {
		props = make(map[string]any)
	}
	m := make(map[string]any, 6)
	if p.AgentID != "" {
		m["agent_id"] = p.AgentID
	}
	if p.SessionID != "" {
		m["session_id"] = p.SessionID
	}
	if p.ToolCallID != "" {
		m["tool_call_id"] = p.ToolCallID
	}
	if p.PromptSHA256 != "" {
		m["prompt_sha256"] = p.PromptSHA256
	}
	if p.SourceURL != "" {
		m["source_url"] = p.SourceURL
	}
	if p.CapturedAt != nil && !p.CapturedAt.IsZero() {
		m["captured_at"] = p.CapturedAt.UTC().Format(time.RFC3339Nano)
	}
	if p.DocumentID != "" {
		m["document_id"] = p.DocumentID
	}
	if p.ChunkIndex > 0 {
		m["chunk_index"] = p.ChunkIndex
	}
	if p.StartOffset > 0 {
		m["start_offset"] = p.StartOffset
	}
	if p.EndOffset > 0 {
		m["end_offset"] = p.EndOffset
	}
	if p.Page > 0 {
		m["page"] = p.Page
	}
	if p.Section != "" {
		m["section"] = p.Section
	}
	props["provenance"] = m
	return props
}

// ExtractProvenance decodes props["provenance"] back into a Provenance struct.
func ExtractProvenance(props map[string]any) *Provenance {
	if props == nil {
		return nil
	}
	raw, ok := props["provenance"]
	if !ok || raw == nil {
		return nil
	}
	if p, ok := raw.(*Provenance); ok && !p.IsZero() {
		return p
	}
	if p, ok := raw.(Provenance); ok && !p.IsZero() {
		return &p
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var p Provenance
	if err := json.Unmarshal(b, &p); err != nil || p.IsZero() {
		return nil
	}
	return &p
}
