package mcp

import "fmt"

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type resourceTemplate struct {
	URITemplate string `json:"uriTemplate"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType"`
}

type promptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required,omitempty"`
}

type promptDefinition struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Arguments   []promptArgument `json:"arguments,omitempty"`
}

func toolDefinitions() []toolDefinition {
	return []toolDefinition{
		{
			Name:        "remember",
			Description: "Store a claim or memory with source credibility tracking, confidence, labels, and optional bi-temporal validity.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "content"},
				"properties": map[string]any{
					"namespace":  map[string]any{"type": "string"},
					"mode":       map[string]any{"type": "string", "enum": []string{"general", "belief_system", "agent_memory", "procedural"}},
					"content":    map[string]any{"type": "string"},
					"source_id":  map[string]any{"type": "string"},
					"confidence": map[string]any{"type": "number", "minimum": 0, "maximum": 1},
					"labels":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"valid_from": map[string]any{"type": "string"},
					"dedup":      map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "recall",
			Description: "Retrieve relevant memories using hybrid lexical/vector/graph scoring with optional max_tokens budget and counterfactual source filters.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "text"},
				"properties": map[string]any{
					"namespace":       map[string]any{"type": "string"},
					"mode":            map[string]any{"type": "string"},
					"text":            map[string]any{"type": "string"},
					"top_k":           map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
					"max_tokens":      map[string]any{"type": "integer", "minimum": 1},
					"labels":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"as_of":           map[string]any{"type": "string"},
					"include_sources": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"exclude_sources": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
			},
		},
		{
			Name:        "recall_view",
			Description: "Query across multiple layered namespaces with per-layer priority weights and optional token budgets.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"layers", "text"},
				"properties": map[string]any{
					"layers":     map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
					"text":       map[string]any{"type": "string"},
					"top_k":      map[string]any{"type": "integer"},
					"max_tokens": map[string]any{"type": "integer"},
				},
			},
		},
		{
			Name:        "contradictions",
			Description: "Compute a structured belief diff listing conflicting claims, supporting evidence chains, and credibility gaps in a namespace.",
			InputSchema: map[string]any{
				"type":       "object",
				"required":   []string{"namespace"},
				"properties": map[string]any{"namespace": map[string]any{"type": "string"}},
			},
		},
		{
			Name:        "retract",
			Description: "Non-destructively retract a claim and cascade through derived_from dependents while preserving audit history.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "node_id"},
				"properties": map[string]any{
					"namespace": map[string]any{"type": "string"},
					"node_id":   map[string]any{"type": "string"},
					"reason":    map[string]any{"type": "string"},
					"max_depth": map[string]any{"type": "integer"},
				},
			},
		},
		{
			Name:        "explain_rank",
			Description: "Compare two claims and explain which score components and graph evidence made one rank higher.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "higher_node_id", "lower_node_id"},
				"properties": map[string]any{
					"namespace":      map[string]any{"type": "string"},
					"mode":           map[string]any{"type": "string"},
					"higher_node_id": map[string]any{"type": "string"},
					"lower_node_id":  map[string]any{"type": "string"},
					"text":           map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "feedback",
			Description: "Record epistemic or utility feedback (validate, refute, useful, stale) on a claim.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "node_id", "action"},
				"properties": map[string]any{
					"namespace": map[string]any{"type": "string"},
					"mode":      map[string]any{"type": "string"},
					"node_id":   map[string]any{"type": "string"},
					"action":    map[string]any{"type": "string", "enum": []string{"validate", "refute", "useful", "stale"}},
					"source_id": map[string]any{"type": "string"},
					"reason":    map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "branch_write",
			Description: "Stage a speculative claim inside an isolated multi-agent memory branch without mutating base.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "branch_id", "content"},
				"properties": map[string]any{
					"namespace":  map[string]any{"type": "string"},
					"branch_id":  map[string]any{"type": "string"},
					"content":    map[string]any{"type": "string"},
					"source_id":  map[string]any{"type": "string"},
					"confidence": map[string]any{"type": "number"},
					"labels":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
			},
		},
		{
			Name:        "branch_diff",
			Description: "Inspect staged claims, conflicts, interference guards, and endorsements for a memory branch.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "branch_id"},
				"properties": map[string]any{
					"namespace": map[string]any{"type": "string"},
					"branch_id": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "branch_endorse",
			Description: "Record a deduplicated peer agent endorsement for promoting a staged memory branch.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "branch_id", "agent_id"},
				"properties": map[string]any{
					"namespace": map[string]any{"type": "string"},
					"branch_id": map[string]any{"type": "string"},
					"agent_id":  map[string]any{"type": "string"},
					"note":      map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "branch_promote",
			Description: "Promote staged branch claims into the base namespace when quorum and conflict gates pass.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "branch_id"},
				"properties": map[string]any{
					"namespace":                map[string]any{"type": "string"},
					"branch_id":                map[string]any{"type": "string"},
					"required_quorum":          map[string]any{"type": "integer"},
					"queue_blocked_for_review": map[string]any{"type": "boolean"},
					"allow_conflicts":          map[string]any{"type": "boolean"},
					"allow_interference":       map[string]any{"type": "boolean"},
					"actor":                    map[string]any{"type": "string"},
					"reason":                   map[string]any{"type": "string"},
				},
			},
		},
	}
}

func resourceTemplates() []resourceTemplate {
	return []resourceTemplate{
		{
			URITemplate: "contextdb://{namespace}/beliefs",
			Name:        "Active Namespace Beliefs",
			Description: "Currently valid beliefs and confidence scores in a namespace.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "contextdb://{namespace}/conflicts",
			Name:        "Contradiction Clusters",
			Description: "Structured belief diff and conflicting claims in a namespace.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "contextdb://{namespace}/review-queue",
			Name:        "Operator Review Queue",
			Description: "Pending epistemic review items, source anomalies, and blocked branch promotions.",
			MimeType:    "application/json",
		},
	}
}

func promptDefinitions() []promptDefinition {
	return []promptDefinition{
		{
			Name:        "contradiction_triage",
			Description: "Guided prompt to inspect conflicting claims in a namespace and recommend validate/refute/retract actions.",
			Arguments: []promptArgument{
				{Name: "namespace", Description: "Namespace to audit", Required: true},
			},
		},
		{
			Name:        "pre_deploy_belief_check",
			Description: "Verify operational assumptions and branch readiness before shipping a change.",
			Arguments: []promptArgument{
				{Name: "namespace", Description: "Operational namespace", Required: true},
				{Name: "topic", Description: "Service or rollout topic", Required: true},
			},
		},
	}
}

func renderPrompt(name string, args map[string]string) (map[string]any, error) {
	ns := args["namespace"]
	if ns == "" {
		ns = "default"
	}
	switch name {
	case "contradiction_triage":
		return map[string]any{
			"description": "Triage active contradictions in " + ns,
			"messages": []map[string]any{{
				"role": "user",
				"content": map[string]any{
					"type": "text",
					"text": fmt.Sprintf("Read resource contextdb://%s/conflicts and call explain_rank on each high-severity pair. Recommend validate, refute, or retract actions with source credibility evidence.", ns),
				},
			}},
		}, nil
	case "pre_deploy_belief_check":
		topic := args["topic"]
		if topic == "" {
			topic = "deployment"
		}
		return map[string]any{
			"description": fmt.Sprintf("Pre-deploy belief verification for %s in %s", topic, ns),
			"messages": []map[string]any{{
				"role": "user",
				"content": map[string]any{
					"type": "text",
					"text": fmt.Sprintf("Call recall(namespace=%q, text=%q) and read contextdb://%s/review-queue. Flag any low-confidence, stale, or contradictory claims before approving rollout.", ns, topic, ns),
				},
			}},
		}, nil
	default:
		return nil, fmt.Errorf("unknown prompt %q", name)
	}
}
