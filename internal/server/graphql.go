package server

import (
	"encoding/json"
	"fmt"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
	"github.com/antiartificial/contextdb/pkg/client"
	"github.com/graphql-go/graphql"
	"github.com/graphql-go/graphql/language/ast"
	"github.com/graphql-go/graphql/language/parser"
	"net/http"
	"strings"
)

type GraphQLServer struct {
	db     *client.DB
	graph  store.GraphStore
	schema graphql.Schema
}

type graphQLRequest struct {
	Query         string         `json:"query"`
	Variables     map[string]any `json:"variables"`
	OperationName string         `json:"operationName"`
}

type graphQLSearchResult struct {
	Nodes      []graphQLNode
	TotalCount int
}

type graphQLNode struct {
	Node            core.Node
	Score           float64
	SimilarityScore float64
	ConfidenceScore float64
	RecencyScore    float64
	UtilityScore    float64
	Breakdown       core.ScoreBreakdown
	RetrievalSource string
}

type graphQLEdge struct {
	Edge  core.Edge
	Graph store.GraphStore
}

// NewGraphQLServer builds the GraphQL endpoint over the client and graph store.
func NewGraphQLServer(db *client.DB) (*GraphQLServer, error) {
	graph, _, _, _ := db.Stores()
	s := &GraphQLServer{db: db, graph: graph}
	schema, err := s.buildSchema()
	if err != nil {
		return nil, err
	}
	s.schema = schema
	return s, nil
}

const (
	maxGraphQLQueryBytes = 64 * 1024
	maxGraphQLDepth      = 8
	maxGraphQLSearchRows = 200
)

func (s *GraphQLServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req graphQLRequest
	switch r.Method {
	case http.MethodGet:
		req.Query = r.URL.Query().Get("query")
		req.OperationName = r.URL.Query().Get("operationName")
	case http.MethodPost:
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	default:
		writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("method not allowed"))
		return
	}
	if strings.TrimSpace(req.Query) == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("missing GraphQL query"))
		return
	}
	if len(req.Query) > maxGraphQLQueryBytes {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("GraphQL query exceeds %d bytes", maxGraphQLQueryBytes))
		return
	}

	doc, err := parser.Parse(parser.ParseParams{Source: req.Query})
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid GraphQL query: %w", err))
		return
	}
	hasMutation, hasAdminMutation, depth := inspectGraphQLDocument(doc)
	if depth > maxGraphQLDepth {
		writeError(w, http.StatusBadRequest, fmt.Errorf("GraphQL query depth %d exceeds limit %d", depth, maxGraphQLDepth))
		return
	}
	if r.Method == http.MethodGet && hasMutation {
		writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("GraphQL mutations require POST"))
		return
	}
	if tok := TokenFromContext(r.Context()); tok.Raw != "" {
		if hasAdminMutation && !tok.HasPermission(PermAdmin) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if hasMutation && !tok.HasPermission(PermWrite) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
	}

	result := graphql.Do(graphql.Params{
		Schema:         s.schema,
		RequestString:  req.Query,
		VariableValues: req.Variables,
		OperationName:  req.OperationName,
		Context:        r.Context(),
	})
	status := http.StatusOK
	if len(result.Errors) > 0 && result.Data == nil {
		status = http.StatusBadRequest
	}
	writeJSON(w, status, result)
}

func inspectGraphQLDocument(doc *ast.Document) (hasMutation, hasAdminMutation bool, maxDepth int) {
	fragments := make(map[string]*ast.FragmentDefinition)
	for _, def := range doc.Definitions {
		if frag, ok := def.(*ast.FragmentDefinition); ok && frag.Name != nil {
			fragments[frag.Name.Value] = frag
		}
	}
	var walk func(ss *ast.SelectionSet, depth int, seen map[string]bool) int
	walk = func(ss *ast.SelectionSet, depth int, seen map[string]bool) int {
		if ss == nil {
			return depth
		}
		best := depth
		for _, sel := range ss.Selections {
			switch node := sel.(type) {
			case *ast.Field:
				if depth == 0 && node.Name != nil {
					switch node.Name.Value {
					case "deliverReviewHandoffWebhook", "retryReviewHandoffWebhook":
						hasAdminMutation = true
					}
				}
				d := walk(node.SelectionSet, depth+1, seen)
				if d > best {
					best = d
				}
			case *ast.InlineFragment:
				d := walk(node.SelectionSet, depth, seen)
				if d > best {
					best = d
				}
			case *ast.FragmentSpread:
				if node.Name == nil || seen[node.Name.Value] {
					continue
				}
				if frag := fragments[node.Name.Value]; frag != nil {
					seen[node.Name.Value] = true
					d := walk(frag.SelectionSet, depth, seen)
					delete(seen, node.Name.Value)
					if d > best {
						best = d
					}
				}
			}
		}
		return best
	}
	for _, def := range doc.Definitions {
		if op, ok := def.(*ast.OperationDefinition); ok {
			if op.Operation == ast.OperationTypeMutation {
				hasMutation = true
			}
			d := walk(op.SelectionSet, 0, map[string]bool{})
			if d > maxDepth {
				maxDepth = d
			}
		}
	}
	return hasMutation, hasAdminMutation, maxDepth
}

func graphqlNamespace(p graphql.ResolveParams) string {
	raw, _ := p.Args["namespace"].(string)
	if raw == "" {
		raw = "default"
	}
	return scopeNamespace(p.Context, raw)
}

type graphQLTypes struct {
	scoreBreakdownType                      *graphql.Object
	sourceType                              *graphql.Object
	featureInfoType                         *graphql.Object
	migrationInfoType                       *graphql.Object
	versionInfoType                         *graphql.Object
	feedbackResultType                      *graphql.Object
	feedbackEventType                       *graphql.Object
	sourceTrustPointType                    *graphql.Object
	reviewItemType                          *graphql.Object
	reviewDecisionType                      *graphql.Object
	reviewEscalationGroupType               *graphql.Object
	reviewEscalationDigestType              *graphql.Object
	reviewHandoffWebhookDeliveryType        *graphql.Object
	reviewHandoffDeliveryReceiptType        *graphql.Object
	reviewHandoffRetryCandidateType         *graphql.Object
	reviewHandoffRetryRecommendationType    *graphql.Object
	reviewHandoffRetryStatusFamilyCountType *graphql.Object
	reviewHandoffRetryOwnerCountType        *graphql.Object
	reviewHandoffRetryEscalationCountType   *graphql.Object
	reviewHandoffRetryFatigueSummaryType    *graphql.Object
	citedClaimType                          *graphql.Object
	narrativeReportType                     *graphql.Object
	knowledgeGapType                        *graphql.Object
	gapReportType                           *graphql.Object
	acquisitionTaskType                     *graphql.Object
	acquisitionPlanType                     *graphql.Object
	nodeType                                *graphql.Object
	edgeType                                *graphql.Object
	filterInput                             *graphql.InputObject
	searchResultType                        *graphql.Object
	rankedNodeExplanationType               *graphql.Object
	rankEvidenceLinkType                    *graphql.Object
	rankEvidenceType                        *graphql.Object
	rankFactorDeltaType                     *graphql.Object
	rankExplanationType                     *graphql.Object
}

func (s *GraphQLServer) buildSchema() (graphql.Schema, error) {
	t := &graphQLTypes{}
	s.initCoreAndEpistemicTypes(t)
	s.initReviewCoreTypes(t)
	s.initReviewHandoffTypes(t)
	s.initGraphAndRankTypes(t)
	return graphql.NewSchema(graphql.SchemaConfig{
		Query:    s.buildQueryObject(t),
		Mutation: s.buildMutationObject(t),
	})
}
