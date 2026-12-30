package server

import (
	"github.com/antiartificial/contextdb/pkg/client"
	"github.com/graphql-go/graphql"
)

func (s *GraphQLServer) initReviewHandoffTypes(t *graphQLTypes) {
	reviewHandoffWebhookDeliveryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "ReviewHandoffWebhookDelivery",
		Fields: graphql.Fields{
			"targetUrl": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.TargetURL, nil
			}},
			"method": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.Method, nil
			}},
			"dryRun": &graphql.Field{Type: graphql.NewNonNull(graphql.Boolean), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.DryRun, nil
			}},
			"eventId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.EventID.String(), nil
			}},
			"plannedAt": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.PlannedAt, nil
			}},
			"totalEscalated": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.TotalEscalated, nil
			}},
			"payloadSha256": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.PayloadSHA256, nil
			}},
			"signature": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.Signature, nil
			}},
			"attempt": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.Attempt, nil
			}},
			"maxAttempts": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.MaxAttempts, nil
			}},
			"executed": &graphql.Field{Type: graphql.NewNonNull(graphql.Boolean), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.Executed, nil
			}},
			"statusCode": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.StatusCode, nil
			}},
			"responseBody": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.ResponseBody, nil
			}},
			"error": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.Error, nil
			}},
			"groups": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(t.reviewEscalationGroupType))), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delivery, _ := p.Source.(client.ReviewHandoffWebhookDelivery)
				return delivery.Groups, nil
			}},
		},
	})

	reviewHandoffDeliveryReceiptType := graphql.NewObject(graphql.ObjectConfig{
		Name: "ReviewHandoffDeliveryReceipt",
		Fields: graphql.Fields{
			"receiptId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				receipt, _ := p.Source.(client.ReviewHandoffDeliveryReceipt)
				return receipt.ReceiptID.String(), nil
			}},
			"digestEventId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				receipt, _ := p.Source.(client.ReviewHandoffDeliveryReceipt)
				return receipt.DigestEventID.String(), nil
			}},
			"targetUrl": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				receipt, _ := p.Source.(client.ReviewHandoffDeliveryReceipt)
				return receipt.TargetURL, nil
			}},
			"deliveredAt": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				receipt, _ := p.Source.(client.ReviewHandoffDeliveryReceipt)
				return receipt.DeliveredAt, nil
			}},
			"owner": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				receipt, _ := p.Source.(client.ReviewHandoffDeliveryReceipt)
				return receipt.Owner, nil
			}},
			"escalationLevel": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				receipt, _ := p.Source.(client.ReviewHandoffDeliveryReceipt)
				return receipt.EscalationLevel, nil
			}},
			"success": &graphql.Field{Type: graphql.NewNonNull(graphql.Boolean), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				receipt, _ := p.Source.(client.ReviewHandoffDeliveryReceipt)
				return receipt.Success, nil
			}},
			"statusCode": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				receipt, _ := p.Source.(client.ReviewHandoffDeliveryReceipt)
				return receipt.StatusCode, nil
			}},
			"payloadSha256": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				receipt, _ := p.Source.(client.ReviewHandoffDeliveryReceipt)
				return receipt.PayloadSHA256, nil
			}},
			"responseSha256": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				receipt, _ := p.Source.(client.ReviewHandoffDeliveryReceipt)
				return receipt.ResponseSHA256, nil
			}},
			"error": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				receipt, _ := p.Source.(client.ReviewHandoffDeliveryReceipt)
				return receipt.Error, nil
			}},
		},
	})

	reviewHandoffRetryCandidateType := graphql.NewObject(graphql.ObjectConfig{
		Name: "ReviewHandoffRetryCandidate",
		Fields: graphql.Fields{
			"digestEventId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				candidate, _ := p.Source.(client.ReviewHandoffRetryCandidate)
				return candidate.DigestEventID.String(), nil
			}},
			"targetUrl": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				candidate, _ := p.Source.(client.ReviewHandoffRetryCandidate)
				return candidate.TargetURL, nil
			}},
			"lastReceiptId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				candidate, _ := p.Source.(client.ReviewHandoffRetryCandidate)
				return candidate.LastReceiptID.String(), nil
			}},
			"lastAttemptAt": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				candidate, _ := p.Source.(client.ReviewHandoffRetryCandidate)
				return candidate.LastAttemptAt, nil
			}},
			"owner": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				candidate, _ := p.Source.(client.ReviewHandoffRetryCandidate)
				return candidate.Owner, nil
			}},
			"escalationLevel": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				candidate, _ := p.Source.(client.ReviewHandoffRetryCandidate)
				return candidate.EscalationLevel, nil
			}},
			"attempts": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				candidate, _ := p.Source.(client.ReviewHandoffRetryCandidate)
				return candidate.Attempts, nil
			}},
			"lastStatusCode": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				candidate, _ := p.Source.(client.ReviewHandoffRetryCandidate)
				return candidate.LastStatusCode, nil
			}},
			"payloadSha256": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				candidate, _ := p.Source.(client.ReviewHandoffRetryCandidate)
				return candidate.PayloadSHA256, nil
			}},
			"lastError": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				candidate, _ := p.Source.(client.ReviewHandoffRetryCandidate)
				return candidate.LastError, nil
			}},
		},
	})

	reviewHandoffRetryRecommendationType := graphql.NewObject(graphql.ObjectConfig{
		Name: "ReviewHandoffRetryRecommendation",
		Fields: graphql.Fields{
			"digestEventId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.DigestEventID.String(), nil
			}},
			"targetUrl": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.TargetURL, nil
			}},
			"lastReceiptId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.LastReceiptID.String(), nil
			}},
			"lastAttemptAt": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.LastAttemptAt, nil
			}},
			"owner": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.Owner, nil
			}},
			"escalationLevel": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.EscalationLevel, nil
			}},
			"attempts": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.Attempts, nil
			}},
			"lastStatusCode": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.LastStatusCode, nil
			}},
			"payloadSha256": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.PayloadSHA256, nil
			}},
			"lastError": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.LastError, nil
			}},
			"recommendedAfter": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.RecommendedAfter, nil
			}},
			"delaySeconds": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.DelaySeconds, nil
			}},
			"ready": &graphql.Field{Type: graphql.NewNonNull(graphql.Boolean), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.Ready, nil
			}},
			"reason": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				recommendation, _ := p.Source.(client.ReviewHandoffRetryRecommendation)
				return recommendation.Reason, nil
			}},
		},
	})

	reviewHandoffRetryStatusFamilyCountType := graphql.NewObject(graphql.ObjectConfig{
		Name: "ReviewHandoffRetryStatusFamilyCount",
		Fields: graphql.Fields{
			"family": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				count, _ := p.Source.(client.ReviewHandoffRetryStatusFamilyCount)
				return count.Family, nil
			}},
			"count": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				count, _ := p.Source.(client.ReviewHandoffRetryStatusFamilyCount)
				return count.Count, nil
			}},
		},
	})

	reviewHandoffRetryOwnerCountType := graphql.NewObject(graphql.ObjectConfig{
		Name: "ReviewHandoffRetryOwnerCount",
		Fields: graphql.Fields{
			"owner": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				count, _ := p.Source.(client.ReviewHandoffRetryOwnerCount)
				return count.Owner, nil
			}},
			"count": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				count, _ := p.Source.(client.ReviewHandoffRetryOwnerCount)
				return count.Count, nil
			}},
		},
	})

	reviewHandoffRetryEscalationCountType := graphql.NewObject(graphql.ObjectConfig{
		Name: "ReviewHandoffRetryEscalationCount",
		Fields: graphql.Fields{
			"escalationLevel": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				count, _ := p.Source.(client.ReviewHandoffRetryEscalationCount)
				return count.EscalationLevel, nil
			}},
			"count": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				count, _ := p.Source.(client.ReviewHandoffRetryEscalationCount)
				return count.Count, nil
			}},
		},
	})

	reviewHandoffRetryFatigueSummaryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "ReviewHandoffRetryFatigueSummary",
		Fields: graphql.Fields{
			"targetUrl": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				summary, _ := p.Source.(client.ReviewHandoffRetryFatigueSummary)
				return summary.TargetURL, nil
			}},
			"candidates": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				summary, _ := p.Source.(client.ReviewHandoffRetryFatigueSummary)
				return summary.Candidates, nil
			}},
			"totalAttempts": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				summary, _ := p.Source.(client.ReviewHandoffRetryFatigueSummary)
				return summary.TotalAttempts, nil
			}},
			"ready": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				summary, _ := p.Source.(client.ReviewHandoffRetryFatigueSummary)
				return summary.Ready, nil
			}},
			"waiting": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				summary, _ := p.Source.(client.ReviewHandoffRetryFatigueSummary)
				return summary.Waiting, nil
			}},
			"statusFamilies": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(reviewHandoffRetryStatusFamilyCountType))), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				summary, _ := p.Source.(client.ReviewHandoffRetryFatigueSummary)
				return summary.StatusFamilies, nil
			}},
			"owners": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(reviewHandoffRetryOwnerCountType))), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				summary, _ := p.Source.(client.ReviewHandoffRetryFatigueSummary)
				return summary.Owners, nil
			}},
			"escalationLevels": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(reviewHandoffRetryEscalationCountType))), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				summary, _ := p.Source.(client.ReviewHandoffRetryFatigueSummary)
				return summary.EscalationLevels, nil
			}},
			"lastStatusCode": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				summary, _ := p.Source.(client.ReviewHandoffRetryFatigueSummary)
				return summary.LastStatusCode, nil
			}},
			"lastError": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				summary, _ := p.Source.(client.ReviewHandoffRetryFatigueSummary)
				return summary.LastError, nil
			}},
			"lastAttemptAt": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				summary, _ := p.Source.(client.ReviewHandoffRetryFatigueSummary)
				return summary.LastAttemptAt, nil
			}},
		},
	})

	t.reviewHandoffWebhookDeliveryType = reviewHandoffWebhookDeliveryType
	t.reviewHandoffDeliveryReceiptType = reviewHandoffDeliveryReceiptType
	t.reviewHandoffRetryCandidateType = reviewHandoffRetryCandidateType
	t.reviewHandoffRetryRecommendationType = reviewHandoffRetryRecommendationType
	t.reviewHandoffRetryStatusFamilyCountType = reviewHandoffRetryStatusFamilyCountType
	t.reviewHandoffRetryOwnerCountType = reviewHandoffRetryOwnerCountType
	t.reviewHandoffRetryEscalationCountType = reviewHandoffRetryEscalationCountType
	t.reviewHandoffRetryFatigueSummaryType = reviewHandoffRetryFatigueSummaryType
}
