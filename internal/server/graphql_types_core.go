package server

import (
	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/pkg/client"
	"github.com/graphql-go/graphql"
)

func (s *GraphQLServer) initCoreAndEpistemicTypes(t *graphQLTypes) {
	scoreBreakdownType := graphql.NewObject(graphql.ObjectConfig{
		Name: "ScoreBreakdown",
		Fields: graphql.Fields{
			"similarity": &graphql.Field{Type: graphql.Float, Resolve: resolveScoreBreakdownFloat(func(b core.ScoreBreakdown) float64 { return b.Similarity })},
			"confidence": &graphql.Field{Type: graphql.Float, Resolve: resolveScoreBreakdownFloat(func(b core.ScoreBreakdown) float64 { return b.Confidence })},
			"recency":    &graphql.Field{Type: graphql.Float, Resolve: resolveScoreBreakdownFloat(func(b core.ScoreBreakdown) float64 { return b.Recency })},
			"utility":    &graphql.Field{Type: graphql.Float, Resolve: resolveScoreBreakdownFloat(func(b core.ScoreBreakdown) float64 { return b.Utility })},
		},
	})

	sourceType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Source",
		Fields: graphql.Fields{
			"id": &graphql.Field{
				Type: graphql.NewNonNull(graphql.ID),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					src, _ := p.Source.(core.Source)
					return src.ID.String(), nil
				},
			},
			"name": &graphql.Field{
				Type: graphql.NewNonNull(graphql.String),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					src, _ := p.Source.(core.Source)
					return src.ExternalID, nil
				},
			},
			"alpha": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				src, _ := p.Source.(core.Source)
				return src.Alpha, nil
			}},
			"beta": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				src, _ := p.Source.(core.Source)
				return src.Beta, nil
			}},
			"effectiveCredibility": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				src, _ := p.Source.(core.Source)
				return src.EffectiveCredibility(), nil
			}},
		},
	})

	featureInfoType := graphql.NewObject(graphql.ObjectConfig{
		Name: "FeatureInfo",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				f, _ := p.Source.(buildinfo.Feature)
				return f.Name, nil
			}},
			"status": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				f, _ := p.Source.(buildinfo.Feature)
				return f.Status, nil
			}},
			"since": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				f, _ := p.Source.(buildinfo.Feature)
				return f.Since, nil
			}},
			"description": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				f, _ := p.Source.(buildinfo.Feature)
				return f.Description, nil
			}},
		},
	})

	migrationInfoType := graphql.NewObject(graphql.ObjectConfig{
		Name: "MigrationInfo",
		Fields: graphql.Fields{
			"version": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				m, _ := p.Source.(buildinfo.Migration)
				return m.Version, nil
			}},
			"name": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				m, _ := p.Source.(buildinfo.Migration)
				return m.Name, nil
			}},
		},
	})

	versionInfoType := graphql.NewObject(graphql.ObjectConfig{
		Name: "VersionInfo",
		Fields: graphql.Fields{
			"version": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				info, _ := p.Source.(buildinfo.Info)
				return info.Version, nil
			}},
			"apiVersion": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				info, _ := p.Source.(buildinfo.Info)
				return info.APIVersion, nil
			}},
			"docsVersion": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				info, _ := p.Source.(buildinfo.Info)
				return info.DocsVersion, nil
			}},
			"compatibility": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				info, _ := p.Source.(buildinfo.Info)
				return info.Compatibility, nil
			}},
			"latestMigration": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				info, _ := p.Source.(buildinfo.Info)
				return info.LatestMigration, nil
			}},
			"recommendedDocs": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				info, _ := p.Source.(buildinfo.Info)
				return info.RecommendedDocs, nil
			}},
			"releaseNotesPath": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				info, _ := p.Source.(buildinfo.Info)
				return info.ReleaseNotesPath, nil
			}},
			"features": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(featureInfoType))),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					info, _ := p.Source.(buildinfo.Info)
					return info.Features, nil
				},
			},
			"migrations": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(migrationInfoType))),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					info, _ := p.Source.(buildinfo.Info)
					return info.Migrations, nil
				},
			},
		},
	})

	citedClaimType := graphql.NewObject(graphql.ObjectConfig{
		Name: "CitedClaim",
		Fields: graphql.Fields{
			"nodeId": &graphql.Field{
				Type: graphql.NewNonNull(graphql.ID),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return citedClaimFromSource(p.Source).NodeID.String(), nil
				},
			},
			"sourceId": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return citedClaimFromSource(p.Source).SourceID, nil
			}},
			"text": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) { return citedClaimFromSource(p.Source).Text, nil }},
			"confidence": &graphql.Field{Type: graphql.Float, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return citedClaimFromSource(p.Source).Confidence, nil
			}},
			"epistemicType": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return citedClaimFromSource(p.Source).EpistemicType, nil
			}},
			"validFrom": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return citedClaimFromSource(p.Source).ValidFrom, nil
			}},
			"validUntil": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return citedClaimFromSource(p.Source).ValidUntil, nil
			}},
			"provenanceDepth": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return citedClaimFromSource(p.Source).ProvenanceDepth, nil
			}},
			"relation": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return citedClaimFromSource(p.Source).Relation, nil
			}},
		},
	})

	narrativeReportType := graphql.NewObject(graphql.ObjectConfig{
		Name: "NarrativeReport",
		Fields: graphql.Fields{
			"nodeId": &graphql.Field{
				Type: graphql.NewNonNull(graphql.ID),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return narrativeReportFromSource(p.Source).NodeID.String(), nil
				},
			},
			"namespace": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return narrativeReportFromSource(p.Source).Namespace, nil
			}},
			"generatedAt": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return narrativeReportFromSource(p.Source).GeneratedAt, nil
			}},
			"summary": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return narrativeReportFromSource(p.Source).Summary, nil
			}},
			"claim": &graphql.Field{Type: citedClaimType, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return narrativeReportFromSource(p.Source).Claim, nil
			}},
			"evidence": &graphql.Field{Type: graphql.NewList(graphql.NewNonNull(citedClaimType)), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return narrativeReportFromSource(p.Source).Evidence, nil
			}},
			"contradictions": &graphql.Field{Type: graphql.NewList(graphql.NewNonNull(citedClaimType)), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return narrativeReportFromSource(p.Source).Contradictions, nil
			}},
			"provenance": &graphql.Field{Type: graphql.NewList(graphql.NewNonNull(citedClaimType)), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return narrativeReportFromSource(p.Source).Provenance, nil
			}},
			"confidenceExplanation": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return narrativeReportFromSource(p.Source).ConfidenceExplanation, nil
			}},
		},
	})

	knowledgeGapType := graphql.NewObject(graphql.ObjectConfig{
		Name: "KnowledgeGap",
		Fields: graphql.Fields{
			"id": &graphql.Field{
				Type: graphql.NewNonNull(graphql.ID),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return knowledgeGapFromSource(p.Source).ID.String(), nil
				},
			},
			"nearestTopics": &graphql.Field{Type: graphql.NewList(graphql.NewNonNull(graphql.String)), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return knowledgeGapFromSource(p.Source).NearestTopics, nil
			}},
			"centroidVector": &graphql.Field{Type: graphql.NewList(graphql.NewNonNull(graphql.Float)), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return float32sToFloat64s(knowledgeGapFromSource(p.Source).CentroidVector), nil
			}},
			"densityScore": &graphql.Field{Type: graphql.Float, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return knowledgeGapFromSource(p.Source).DensityScore, nil
			}},
			"confidenceGap": &graphql.Field{Type: graphql.Float, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return knowledgeGapFromSource(p.Source).ConfidenceGap, nil
			}},
			"temporalGapSeconds": &graphql.Field{Type: graphql.Float, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return knowledgeGapFromSource(p.Source).TemporalGap.Seconds(), nil
			}},
		},
	})

	gapReportType := graphql.NewObject(graphql.ObjectConfig{
		Name: "GapReport",
		Fields: graphql.Fields{
			"namespace": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return gapReportFromSource(p.Source).Namespace, nil
			}},
			"gaps": &graphql.Field{Type: graphql.NewList(graphql.NewNonNull(knowledgeGapType)), Resolve: func(p graphql.ResolveParams) (interface{}, error) { return gapReportFromSource(p.Source).Gaps, nil }},
			"coverageScore": &graphql.Field{Type: graphql.Float, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return gapReportFromSource(p.Source).CoverageScore, nil
			}},
			"totalNodes": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return gapReportFromSource(p.Source).TotalNodes, nil
			}},
			"gapsDetected": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return gapReportFromSource(p.Source).GapsDetected, nil
			}},
		},
	})

	acquisitionTaskType := graphql.NewObject(graphql.ObjectConfig{
		Name: "AcquisitionTask",
		Fields: graphql.Fields{
			"id": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				t, _ := p.Source.(client.AcquisitionTask)
				return t.ID, nil
			}},
			"type": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				t, _ := p.Source.(client.AcquisitionTask)
				return t.Type, nil
			}},
			"priority": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				t, _ := p.Source.(client.AcquisitionTask)
				return t.Priority, nil
			}},
			"description": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				t, _ := p.Source.(client.AcquisitionTask)
				return t.Description, nil
			}},
			"prompt": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				t, _ := p.Source.(client.AcquisitionTask)
				return t.Prompt, nil
			}},
			"relatedNodeIds": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(graphql.ID))), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				t, _ := p.Source.(client.AcquisitionTask)
				out := make([]string, len(t.RelatedNodeIDs))
				for i, id := range t.RelatedNodeIDs {
					out[i] = id.String()
				}
				return out, nil
			}},
			"nearestTopics": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(graphql.String))), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				t, _ := p.Source.(client.AcquisitionTask)
				return t.NearestTopics, nil
			}},
		},
	})

	acquisitionPlanType := graphql.NewObject(graphql.ObjectConfig{
		Name: "AcquisitionPlan",
		Fields: graphql.Fields{
			"namespace": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				plan, _ := p.Source.(*client.AcquisitionPlan)
				if plan == nil {
					return "", nil
				}
				return plan.Namespace, nil
			}},
			"coverageScore": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				plan, _ := p.Source.(*client.AcquisitionPlan)
				if plan == nil {
					return 0, nil
				}
				return plan.CoverageScore, nil
			}},
			"totalNodes": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				plan, _ := p.Source.(*client.AcquisitionPlan)
				if plan == nil {
					return 0, nil
				}
				return plan.TotalNodes, nil
			}},
			"tasks": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(acquisitionTaskType))), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				plan, _ := p.Source.(*client.AcquisitionPlan)
				if plan == nil {
					return []client.AcquisitionTask{}, nil
				}
				return plan.Tasks, nil
			}},
		},
	})

	t.scoreBreakdownType = scoreBreakdownType
	t.sourceType = sourceType
	t.featureInfoType = featureInfoType
	t.migrationInfoType = migrationInfoType
	t.versionInfoType = versionInfoType
	t.citedClaimType = citedClaimType
	t.narrativeReportType = narrativeReportType
	t.knowledgeGapType = knowledgeGapType
	t.gapReportType = gapReportType
	t.acquisitionTaskType = acquisitionTaskType
	t.acquisitionPlanType = acquisitionPlanType
}
