package server

import (
	"github.com/graphql-go/graphql"
)

func (s *GraphQLServer) buildQueryObject(t *graphQLTypes) *graphql.Object {
	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"search": &graphql.Field{
				Type: graphql.NewNonNull(t.searchResultType),
				Args: graphql.FieldConfigArgument{
					"namespace": &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":      &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"query":     &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
					"filter":    &graphql.ArgumentConfig{Type: t.filterInput},
					"limit":     &graphql.ArgumentConfig{Type: graphql.Int, DefaultValue: 10},
				},
				Resolve: s.resolveSearch,
			},
			"explainRank": &graphql.Field{
				Type: graphql.NewNonNull(t.rankExplanationType),
				Args: graphql.FieldConfigArgument{
					"namespace":   &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":        &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"nodeId":      &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
					"otherNodeId": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
					"text":        &graphql.ArgumentConfig{Type: graphql.String},
					"vector":      &graphql.ArgumentConfig{Type: graphql.NewList(graphql.Float)},
					"maxDepth":    &graphql.ArgumentConfig{Type: graphql.Int},
				},
				Resolve: s.resolveExplainRank,
			},
			"narrative": &graphql.Field{
				Type: t.narrativeReportType,
				Args: graphql.FieldConfigArgument{
					"namespace": &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":      &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"nodeId":    &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
				},
				Resolve: s.resolveNarrative,
			},
			"knowledgeGaps": &graphql.Field{
				Type: graphql.NewNonNull(t.gapReportType),
				Args: graphql.FieldConfigArgument{
					"namespace":  &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":       &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"topK":       &graphql.ArgumentConfig{Type: graphql.Int},
					"minGapSize": &graphql.ArgumentConfig{Type: graphql.Float},
					"maxGaps":    &graphql.ArgumentConfig{Type: graphql.Int},
				},
				Resolve: s.resolveKnowledgeGaps,
			},
			"acquisitionPlan": &graphql.Field{
				Type: graphql.NewNonNull(t.acquisitionPlanType),
				Args: graphql.FieldConfigArgument{
					"namespace":  &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":       &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"topK":       &graphql.ArgumentConfig{Type: graphql.Int},
					"minGapSize": &graphql.ArgumentConfig{Type: graphql.Float},
					"maxGaps":    &graphql.ArgumentConfig{Type: graphql.Int},
					"budget":     &graphql.ArgumentConfig{Type: graphql.Int},
				},
				Resolve: s.resolveAcquisitionPlan,
			},
			"version": &graphql.Field{
				Type:    graphql.NewNonNull(t.versionInfoType),
				Resolve: s.resolveVersionInfo,
			},
			"features": &graphql.Field{
				Type:    graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.featureInfoType))),
				Resolve: s.resolveFeatures,
			},
			"migrations": &graphql.Field{
				Type:    graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.migrationInfoType))),
				Resolve: s.resolveMigrations,
			},
			"feedbackEvents": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.feedbackEventType))),
				Args: graphql.FieldConfigArgument{
					"namespace": &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":      &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"after":     &graphql.ArgumentConfig{Type: graphql.DateTime},
				},
				Resolve: s.resolveFeedbackEvents,
			},
			"sourceTrustTimeline": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.sourceTrustPointType))),
				Args: graphql.FieldConfigArgument{
					"namespace": &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":      &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"sourceId":  &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
					"after":     &graphql.ArgumentConfig{Type: graphql.DateTime},
				},
				Resolve: s.resolveSourceTrustTimeline,
			},
			"reviewQueue": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.reviewItemType))),
				Args: graphql.FieldConfigArgument{
					"namespace":                       &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":                            &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"after":                           &graphql.ArgumentConfig{Type: graphql.DateTime},
					"lowConfidenceThreshold":          &graphql.ArgumentConfig{Type: graphql.Float},
					"sourceTrustThreshold":            &graphql.ArgumentConfig{Type: graphql.Float},
					"sourceTrustDropThreshold":        &graphql.ArgumentConfig{Type: graphql.Float},
					"sourceRefutationThreshold":       &graphql.ArgumentConfig{Type: graphql.Int},
					"escalationAfterHours":            &graphql.ArgumentConfig{Type: graphql.Float},
					"sourceAnomalyEscalationPriority": &graphql.ArgumentConfig{Type: graphql.Float},
					"types":                           &graphql.ArgumentConfig{Type: graphql.NewList(graphql.NewNonNull(graphql.String))},
					"sourceId":                        &graphql.ArgumentConfig{Type: graphql.String},
					"status":                          &graphql.ArgumentConfig{Type: graphql.String},
					"owner":                           &graphql.ArgumentConfig{Type: graphql.String},
					"limit":                           &graphql.ArgumentConfig{Type: graphql.Int},
				},
				Resolve: s.resolveReviewQueue,
			},
			"reviewEscalationDigest": &graphql.Field{
				Type: graphql.NewNonNull(t.reviewEscalationDigestType),
				Args: graphql.FieldConfigArgument{
					"namespace":                       &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":                            &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"after":                           &graphql.ArgumentConfig{Type: graphql.DateTime},
					"lowConfidenceThreshold":          &graphql.ArgumentConfig{Type: graphql.Float},
					"sourceTrustThreshold":            &graphql.ArgumentConfig{Type: graphql.Float},
					"sourceTrustDropThreshold":        &graphql.ArgumentConfig{Type: graphql.Float},
					"sourceRefutationThreshold":       &graphql.ArgumentConfig{Type: graphql.Int},
					"escalationAfterHours":            &graphql.ArgumentConfig{Type: graphql.Float},
					"sourceAnomalyEscalationPriority": &graphql.ArgumentConfig{Type: graphql.Float},
					"types":                           &graphql.ArgumentConfig{Type: graphql.NewList(graphql.NewNonNull(graphql.String))},
					"sourceId":                        &graphql.ArgumentConfig{Type: graphql.String},
					"status":                          &graphql.ArgumentConfig{Type: graphql.String},
					"owner":                           &graphql.ArgumentConfig{Type: graphql.String},
					"limit":                           &graphql.ArgumentConfig{Type: graphql.Int},
				},
				Resolve: s.resolveReviewEscalationDigest,
			},
			"reviewEscalationDigests": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.reviewEscalationDigestType))),
				Args: graphql.FieldConfigArgument{
					"namespace": &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":      &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"after":     &graphql.ArgumentConfig{Type: graphql.DateTime},
				},
				Resolve: s.resolveReviewEscalationDigests,
			},
			"reviewHandoffs": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.reviewEscalationDigestType))),
				Args: graphql.FieldConfigArgument{
					"namespace":       &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":            &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"after":           &graphql.ArgumentConfig{Type: graphql.DateTime},
					"owner":           &graphql.ArgumentConfig{Type: graphql.String},
					"escalationLevel": &graphql.ArgumentConfig{Type: graphql.String},
					"limit":           &graphql.ArgumentConfig{Type: graphql.Int},
				},
				Resolve: s.resolveReviewHandoffs,
			},
			"reviewHandoffWebhookPlan": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.reviewHandoffWebhookDeliveryType))),
				Args: graphql.FieldConfigArgument{
					"namespace":       &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":            &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"after":           &graphql.ArgumentConfig{Type: graphql.DateTime},
					"owner":           &graphql.ArgumentConfig{Type: graphql.String},
					"escalationLevel": &graphql.ArgumentConfig{Type: graphql.String},
					"limit":           &graphql.ArgumentConfig{Type: graphql.Int},
					"targetUrl":       &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
					"secret":          &graphql.ArgumentConfig{Type: graphql.String},
					"maxAttempts":     &graphql.ArgumentConfig{Type: graphql.Int},
				},
				Resolve: s.resolveReviewHandoffWebhookPlan,
			},
			"reviewHandoffDeliveryReceipts": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.reviewHandoffDeliveryReceiptType))),
				Args: graphql.FieldConfigArgument{
					"namespace": &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":      &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"after":     &graphql.ArgumentConfig{Type: graphql.DateTime},
				},
				Resolve: s.resolveReviewHandoffDeliveryReceipts,
			},
			"reviewHandoffRetryCandidates": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.reviewHandoffRetryCandidateType))),
				Args: graphql.FieldConfigArgument{
					"namespace": &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":      &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"after":     &graphql.ArgumentConfig{Type: graphql.DateTime},
				},
				Resolve: s.resolveReviewHandoffRetryCandidates,
			},
			"reviewHandoffRetryRecommendations": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.reviewHandoffRetryRecommendationType))),
				Args: graphql.FieldConfigArgument{
					"namespace": &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":      &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"after":     &graphql.ArgumentConfig{Type: graphql.DateTime},
				},
				Resolve: s.resolveReviewHandoffRetryRecommendations,
			},
			"reviewHandoffRetryFatigue": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.reviewHandoffRetryFatigueSummaryType))),
				Args: graphql.FieldConfigArgument{
					"namespace":       &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":            &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"after":           &graphql.ArgumentConfig{Type: graphql.DateTime},
					"preset":          &graphql.ArgumentConfig{Type: graphql.String},
					"owner":           &graphql.ArgumentConfig{Type: graphql.String},
					"escalationLevel": &graphql.ArgumentConfig{Type: graphql.String},
				},
				Resolve: s.resolveReviewHandoffRetryFatigue,
			},
			"reviewDecisions": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.reviewDecisionType))),
				Args: graphql.FieldConfigArgument{
					"namespace": &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":      &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"after":     &graphql.ArgumentConfig{Type: graphql.DateTime},
				},
				Resolve: s.resolveReviewDecisions,
			},
		},
	})

	return queryType
}

func (s *GraphQLServer) buildMutationObject(t *graphQLTypes) *graphql.Object {
	feedbackArgs := graphql.FieldConfigArgument{
		"namespace": &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
		"mode":      &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
		"nodeId":    &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
		"reason":    &graphql.ArgumentConfig{Type: graphql.String},
		"quality":   &graphql.ArgumentConfig{Type: graphql.Int},
	}
	mutationType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Mutation",
		Fields: graphql.Fields{
			"recordReviewDecision": &graphql.Field{
				Type: graphql.NewNonNull(t.reviewDecisionType),
				Args: graphql.FieldConfigArgument{
					"namespace": &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":      &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"reviewId":  &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
					"status":    &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
					"owner":     &graphql.ArgumentConfig{Type: graphql.String},
					"decision":  &graphql.ArgumentConfig{Type: graphql.String},
					"note":      &graphql.ArgumentConfig{Type: graphql.String},
					"recheckAt": &graphql.ArgumentConfig{Type: graphql.DateTime},
				},
				Resolve: s.resolveRecordReviewDecision,
			},
			"recordReviewEscalationDigest": &graphql.Field{
				Type: graphql.NewNonNull(t.reviewEscalationDigestType),
				Args: graphql.FieldConfigArgument{
					"namespace":                       &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":                            &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"note":                            &graphql.ArgumentConfig{Type: graphql.String},
					"after":                           &graphql.ArgumentConfig{Type: graphql.DateTime},
					"lowConfidenceThreshold":          &graphql.ArgumentConfig{Type: graphql.Float},
					"sourceTrustThreshold":            &graphql.ArgumentConfig{Type: graphql.Float},
					"sourceTrustDropThreshold":        &graphql.ArgumentConfig{Type: graphql.Float},
					"sourceRefutationThreshold":       &graphql.ArgumentConfig{Type: graphql.Int},
					"escalationAfterHours":            &graphql.ArgumentConfig{Type: graphql.Float},
					"sourceAnomalyEscalationPriority": &graphql.ArgumentConfig{Type: graphql.Float},
					"types":                           &graphql.ArgumentConfig{Type: graphql.NewList(graphql.NewNonNull(graphql.String))},
					"sourceId":                        &graphql.ArgumentConfig{Type: graphql.String},
					"status":                          &graphql.ArgumentConfig{Type: graphql.String},
					"owner":                           &graphql.ArgumentConfig{Type: graphql.String},
					"limit":                           &graphql.ArgumentConfig{Type: graphql.Int},
				},
				Resolve: s.resolveRecordReviewEscalationDigest,
			},
			"deliverReviewHandoffWebhook": &graphql.Field{
				Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.reviewHandoffWebhookDeliveryType))),
				Args: graphql.FieldConfigArgument{
					"namespace":       &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":            &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"after":           &graphql.ArgumentConfig{Type: graphql.DateTime},
					"owner":           &graphql.ArgumentConfig{Type: graphql.String},
					"escalationLevel": &graphql.ArgumentConfig{Type: graphql.String},
					"limit":           &graphql.ArgumentConfig{Type: graphql.Int},
					"targetUrl":       &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
					"secret":          &graphql.ArgumentConfig{Type: graphql.String},
					"maxAttempts":     &graphql.ArgumentConfig{Type: graphql.Int},
					"execute":         &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.Boolean)},
					"timeoutMs":       &graphql.ArgumentConfig{Type: graphql.Int},
				},
				Resolve: s.resolveDeliverReviewHandoffWebhook,
			},
			"retryReviewHandoffWebhook": &graphql.Field{
				Type: graphql.NewNonNull(t.reviewHandoffWebhookDeliveryType),
				Args: graphql.FieldConfigArgument{
					"namespace":     &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "default"},
					"mode":          &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "general"},
					"after":         &graphql.ArgumentConfig{Type: graphql.DateTime},
					"digestEventId": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
					"targetUrl":     &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
					"secret":        &graphql.ArgumentConfig{Type: graphql.String},
					"maxAttempts":   &graphql.ArgumentConfig{Type: graphql.Int},
					"execute":       &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.Boolean)},
					"timeoutMs":     &graphql.ArgumentConfig{Type: graphql.Int},
				},
				Resolve: s.resolveRetryReviewHandoffWebhook,
			},
			"validateClaim": &graphql.Field{
				Type:    graphql.NewNonNull(t.feedbackResultType),
				Args:    feedbackArgs,
				Resolve: s.resolveFeedbackMutation("validate"),
			},
			"refuteClaim": &graphql.Field{
				Type:    graphql.NewNonNull(t.feedbackResultType),
				Args:    feedbackArgs,
				Resolve: s.resolveFeedbackMutation("refute"),
			},
			"markUseful": &graphql.Field{
				Type:    graphql.NewNonNull(t.feedbackResultType),
				Args:    feedbackArgs,
				Resolve: s.resolveFeedbackMutation("useful"),
			},
			"markStale": &graphql.Field{
				Type:    graphql.NewNonNull(t.feedbackResultType),
				Args:    feedbackArgs,
				Resolve: s.resolveFeedbackMutation("stale"),
			},
		},
	})

	return mutationType
}
