package server

import (
	"github.com/google/uuid"
	"github.com/graphql-go/graphql"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/pkg/client"
)

func (s *GraphQLServer) initGraphAndRankTypes(t *graphQLTypes) {
	var nodeType *graphql.Object
	edgeType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Edge",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"id": &graphql.Field{
					Type: graphql.NewNonNull(graphql.ID),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						edge := graphQLEdgeFromSource(p.Source)
						return edge.Edge.ID.String(), nil
					},
				},
				"type": &graphql.Field{
					Type: graphql.NewNonNull(graphql.String),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						edge := graphQLEdgeFromSource(p.Source)
						return edge.Edge.Type, nil
					},
				},
				"from": &graphql.Field{
					Type: graphql.NewNonNull(nodeType),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						edge := graphQLEdgeFromSource(p.Source)
						return edge.resolveNode(p, edge.Edge.Src)
					},
				},
				"to": &graphql.Field{
					Type: graphql.NewNonNull(nodeType),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						edge := graphQLEdgeFromSource(p.Source)
						return edge.resolveNode(p, edge.Edge.Dst)
					},
				},
				"weight": &graphql.Field{
					Type: graphql.NewNonNull(graphql.Float),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						edge := graphQLEdgeFromSource(p.Source)
						return edge.Edge.Weight, nil
					},
				},
				"credibility": &graphql.Field{
					Type: graphql.NewNonNull(graphql.Float),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						edge := graphQLEdgeFromSource(p.Source)
						if v, ok := edge.Edge.Properties["credibility"].(float64); ok {
							return v, nil
						}
						return edge.Edge.Weight, nil
					},
				},
			}
		}),
	})

	nodeType = graphql.NewObject(graphql.ObjectConfig{
		Name: "Node",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"id": &graphql.Field{
					Type: graphql.NewNonNull(graphql.ID),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						n := graphQLNodeFromSource(p.Source)
						return n.Node.ID.String(), nil
					},
				},
				"content": &graphql.Field{
					Type: graphql.NewNonNull(graphql.String),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						n := graphQLNodeFromSource(p.Source)
						return core.NodeText(n.Node), nil
					},
				},
				"vector": &graphql.Field{
					Type: graphql.NewList(graphql.NewNonNull(graphql.Float)),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						n := graphQLNodeFromSource(p.Source)
						return float32sToFloat64s(n.Node.Vector), nil
					},
				},
				"credibility": &graphql.Field{
					Type: graphql.NewNonNull(graphql.Float),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						n := graphQLNodeFromSource(p.Source)
						return n.Node.Confidence, nil
					},
				},
				"validFrom": &graphql.Field{
					Type: graphql.DateTime,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						n := graphQLNodeFromSource(p.Source)
						return n.Node.ValidFrom, nil
					},
				},
				"validTo": &graphql.Field{
					Type: graphql.DateTime,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						n := graphQLNodeFromSource(p.Source)
						return n.Node.ValidUntil, nil
					},
				},
				"score":           &graphql.Field{Type: graphql.Float, Resolve: resolveGraphQLNodeFloat(func(n graphQLNode) float64 { return n.Score })},
				"similarityScore": &graphql.Field{Type: graphql.Float, Resolve: resolveGraphQLNodeFloat(func(n graphQLNode) float64 { return n.SimilarityScore })},
				"confidenceScore": &graphql.Field{Type: graphql.Float, Resolve: resolveGraphQLNodeFloat(func(n graphQLNode) float64 { return n.ConfidenceScore })},
				"recencyScore":    &graphql.Field{Type: graphql.Float, Resolve: resolveGraphQLNodeFloat(func(n graphQLNode) float64 { return n.RecencyScore })},
				"utilityScore":    &graphql.Field{Type: graphql.Float, Resolve: resolveGraphQLNodeFloat(func(n graphQLNode) float64 { return n.UtilityScore })},
				"scoreBreakdown": &graphql.Field{
					Type: t.scoreBreakdownType,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						n := graphQLNodeFromSource(p.Source)
						return n.Breakdown, nil
					},
				},
				"retrievalSource": &graphql.Field{
					Type: graphql.String,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						n := graphQLNodeFromSource(p.Source)
						return n.RetrievalSource, nil
					},
				},
				"edges": &graphql.Field{
					Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(edgeType))),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						n := graphQLNodeFromSource(p.Source)
						edges, err := s.graph.EdgesFrom(p.Context, n.Node.Namespace, n.Node.ID, nil)
						if err != nil {
							return nil, err
						}
						out := make([]graphQLEdge, len(edges))
						for i, edge := range edges {
							out[i] = graphQLEdge{Edge: edge, Graph: s.graph}
						}
						return out, nil
					},
				},
				"sources": &graphql.Field{
					Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.sourceType))),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						n := graphQLNodeFromSource(p.Source)
						sourceID, _ := n.Node.Properties["source_id"].(string)
						if sourceID == "" {
							return []core.Source{}, nil
						}
						src, err := s.graph.GetSourceByExternalID(p.Context, n.Node.Namespace, sourceID)
						if err != nil || src == nil {
							return []core.Source{}, err
						}
						return []core.Source{*src}, nil
					},
				},
			}
		}),
	})

	var filterInput *graphql.InputObject
	filterInput = graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "FilterInput",
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			return graphql.InputObjectConfigFieldMap{
				"and":                  &graphql.InputObjectFieldConfig{Type: graphql.NewList(filterInput)},
				"or":                   &graphql.InputObjectFieldConfig{Type: graphql.NewList(filterInput)},
				"not":                  &graphql.InputObjectFieldConfig{Type: filterInput},
				"contentContains":      &graphql.InputObjectFieldConfig{Type: graphql.String},
				"similarityMin":        &graphql.InputObjectFieldConfig{Type: graphql.Float},
				"hasEdgeTo":            &graphql.InputObjectFieldConfig{Type: graphql.NewList(graphql.ID)},
				"edgeTypes":            &graphql.InputObjectFieldConfig{Type: graphql.NewList(graphql.String)},
				"edgeWeightMin":        &graphql.InputObjectFieldConfig{Type: graphql.Float},
				"sourceCredibilityMin": &graphql.InputObjectFieldConfig{Type: graphql.Float},
				"sourceCredibilityMax": &graphql.InputObjectFieldConfig{Type: graphql.Float},
				"validAt":              &graphql.InputObjectFieldConfig{Type: graphql.DateTime},
				"validFromBefore":      &graphql.InputObjectFieldConfig{Type: graphql.DateTime},
				"validToAfter":         &graphql.InputObjectFieldConfig{Type: graphql.DateTime},
			}
		}),
	})

	searchResultType := graphql.NewObject(graphql.ObjectConfig{
		Name: "SearchResult",
		Fields: graphql.Fields{
			"nodes":      &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(nodeType)))},
			"totalCount": &graphql.Field{Type: graphql.NewNonNull(graphql.Int)},
		},
	})

	rankedNodeExplanationType := graphql.NewObject(graphql.ObjectConfig{
		Name: "RankedNodeExplanation",
		Fields: graphql.Fields{
			"nodeId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				n, _ := p.Source.(client.RankedNodeExplanation)
				return n.NodeID.String(), nil
			}},
			"text": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				n, _ := p.Source.(client.RankedNodeExplanation)
				return n.Text, nil
			}},
			"score": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				n, _ := p.Source.(client.RankedNodeExplanation)
				return n.Score, nil
			}},
			"similarityScore": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				n, _ := p.Source.(client.RankedNodeExplanation)
				return n.SimilarityScore, nil
			}},
			"confidenceScore": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				n, _ := p.Source.(client.RankedNodeExplanation)
				return n.ConfidenceScore, nil
			}},
			"recencyScore": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				n, _ := p.Source.(client.RankedNodeExplanation)
				return n.RecencyScore, nil
			}},
			"utilityScore": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				n, _ := p.Source.(client.RankedNodeExplanation)
				return n.UtilityScore, nil
			}},
			"scoreBreakdown": &graphql.Field{Type: graphql.NewNonNull(t.scoreBreakdownType), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				n, _ := p.Source.(client.RankedNodeExplanation)
				return n.ScoreBreakdown, nil
			}},
			"retrievalSource": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				n, _ := p.Source.(client.RankedNodeExplanation)
				return n.RetrievalSource, nil
			}},
		},
	})

	rankEvidenceLinkType := graphql.NewObject(graphql.ObjectConfig{
		Name: "RankEvidenceLink",
		Fields: graphql.Fields{
			"nodeId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				link, _ := p.Source.(client.RankEvidenceLink)
				return link.NodeID.String(), nil
			}},
			"edgeId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				link, _ := p.Source.(client.RankEvidenceLink)
				return link.EdgeID.String(), nil
			}},
			"edgeWeight": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				link, _ := p.Source.(client.RankEvidenceLink)
				return link.EdgeWeight, nil
			}},
			"confidence": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				link, _ := p.Source.(client.RankEvidenceLink)
				return link.Confidence, nil
			}},
			"text": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				link, _ := p.Source.(client.RankEvidenceLink)
				return link.Text, nil
			}},
		},
	})

	rankEvidenceType := graphql.NewObject(graphql.ObjectConfig{
		Name: "RankEvidence",
		Fields: graphql.Fields{
			"compoundConfidence": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				evidence, _ := p.Source.(client.RankEvidence)
				return evidence.CompoundConfidence, nil
			}},
			"supportCount": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				evidence, _ := p.Source.(client.RankEvidence)
				return evidence.SupportCount, nil
			}},
			"links": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(rankEvidenceLinkType))), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				evidence, _ := p.Source.(client.RankEvidence)
				return evidence.Links, nil
			}},
		},
	})

	rankedNodeExplanationType.AddFieldConfig("evidence", &graphql.Field{
		Type: graphql.NewNonNull(rankEvidenceType),
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			n, _ := p.Source.(client.RankedNodeExplanation)
			return n.Evidence, nil
		},
	})

	rankFactorDeltaType := graphql.NewObject(graphql.ObjectConfig{
		Name: "RankFactorDelta",
		Fields: graphql.Fields{
			"factor": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				f, _ := p.Source.(client.RankFactorDelta)
				return f.Factor, nil
			}},
			"nodeContribution": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				f, _ := p.Source.(client.RankFactorDelta)
				return f.NodeContribution, nil
			}},
			"otherContribution": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				f, _ := p.Source.(client.RankFactorDelta)
				return f.OtherContribution, nil
			}},
			"delta": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				f, _ := p.Source.(client.RankFactorDelta)
				return f.Delta, nil
			}},
		},
	})

	rankExplanationType := graphql.NewObject(graphql.ObjectConfig{
		Name: "RankExplanation",
		Fields: graphql.Fields{
			"node": &graphql.Field{Type: graphql.NewNonNull(rankedNodeExplanationType), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				e, _ := p.Source.(*client.RankExplanation)
				if e == nil {
					return client.RankedNodeExplanation{}, nil
				}
				return e.Node, nil
			}},
			"other": &graphql.Field{Type: graphql.NewNonNull(rankedNodeExplanationType), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				e, _ := p.Source.(*client.RankExplanation)
				if e == nil {
					return client.RankedNodeExplanation{}, nil
				}
				return e.Other, nil
			}},
			"winnerNodeId": &graphql.Field{Type: graphql.ID, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				e, _ := p.Source.(*client.RankExplanation)
				if e == nil || e.WinnerNodeID == uuid.Nil {
					return nil, nil
				}
				return e.WinnerNodeID.String(), nil
			}},
			"loserNodeId": &graphql.Field{Type: graphql.ID, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				e, _ := p.Source.(*client.RankExplanation)
				if e == nil || e.LoserNodeID == uuid.Nil {
					return nil, nil
				}
				return e.LoserNodeID.String(), nil
			}},
			"margin": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				e, _ := p.Source.(*client.RankExplanation)
				if e == nil {
					return 0, nil
				}
				return e.Margin, nil
			}},
			"summary": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				e, _ := p.Source.(*client.RankExplanation)
				if e == nil {
					return "", nil
				}
				return e.Summary, nil
			}},
			"factors": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(rankFactorDeltaType))), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				e, _ := p.Source.(*client.RankExplanation)
				if e == nil {
					return []client.RankFactorDelta{}, nil
				}
				return e.Factors, nil
			}},
		},
	})

	t.nodeType = nodeType
	t.edgeType = edgeType
	t.filterInput = filterInput
	t.searchResultType = searchResultType
	t.rankedNodeExplanationType = rankedNodeExplanationType
	t.rankEvidenceLinkType = rankEvidenceLinkType
	t.rankEvidenceType = rankEvidenceType
	t.rankFactorDeltaType = rankFactorDeltaType
	t.rankExplanationType = rankExplanationType
}
