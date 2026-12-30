package server

import (
	"github.com/google/uuid"
	"github.com/graphql-go/graphql"

	"github.com/antiartificial/contextdb/pkg/client"
)

func (s *GraphQLServer) initReviewCoreTypes(t *graphQLTypes) {
	feedbackResultType := graphql.NewObject(graphql.ObjectConfig{
		Name: "FeedbackResult",
		Fields: graphql.Fields{
			"nodeId":            &graphql.Field{Type: graphql.NewNonNull(graphql.ID)},
			"action":            &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
			"confidence":        &graphql.Field{Type: graphql.NewNonNull(graphql.Float)},
			"utility":           &graphql.Field{Type: graphql.NewNonNull(graphql.Float)},
			"sourceId":          &graphql.Field{Type: graphql.String},
			"sourceCredibility": &graphql.Field{Type: graphql.Float},
			"reason":            &graphql.Field{Type: graphql.String},
		},
	})

	feedbackEventType := graphql.NewObject(graphql.ObjectConfig{
		Name: "FeedbackEvent",
		Fields: graphql.Fields{
			"eventId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				event, _ := p.Source.(client.FeedbackEvent)
				return event.EventID.String(), nil
			}},
			"namespace": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				event, _ := p.Source.(client.FeedbackEvent)
				return event.Namespace, nil
			}},
			"nodeId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				event, _ := p.Source.(client.FeedbackEvent)
				return event.NodeID.String(), nil
			}},
			"nodeVersion": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				event, _ := p.Source.(client.FeedbackEvent)
				return int(event.NodeVersion), nil
			}},
			"action": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				event, _ := p.Source.(client.FeedbackEvent)
				return event.Action, nil
			}},
			"confidence": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				event, _ := p.Source.(client.FeedbackEvent)
				return event.Confidence, nil
			}},
			"utility": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				event, _ := p.Source.(client.FeedbackEvent)
				return event.Utility, nil
			}},
			"sourceId": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				event, _ := p.Source.(client.FeedbackEvent)
				return event.SourceID, nil
			}},
			"sourceCredibility": &graphql.Field{Type: graphql.Float, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				event, _ := p.Source.(client.FeedbackEvent)
				return event.SourceCredibility, nil
			}},
			"reason": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				event, _ := p.Source.(client.FeedbackEvent)
				return event.Reason, nil
			}},
			"quality": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				event, _ := p.Source.(client.FeedbackEvent)
				return event.Quality, nil
			}},
			"txTime": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				event, _ := p.Source.(client.FeedbackEvent)
				return event.TxTime, nil
			}},
		},
	})

	sourceTrustPointType := graphql.NewObject(graphql.ObjectConfig{
		Name: "SourceTrustPoint",
		Fields: graphql.Fields{
			"sourceId": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				point, _ := p.Source.(client.SourceTrustPoint)
				return point.SourceID, nil
			}},
			"nodeId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				point, _ := p.Source.(client.SourceTrustPoint)
				return point.NodeID.String(), nil
			}},
			"action": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				point, _ := p.Source.(client.SourceTrustPoint)
				return point.Action, nil
			}},
			"sourceCredibility": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				point, _ := p.Source.(client.SourceTrustPoint)
				return point.SourceCredibility, nil
			}},
			"reason": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				point, _ := p.Source.(client.SourceTrustPoint)
				return point.Reason, nil
			}},
			"txTime": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				point, _ := p.Source.(client.SourceTrustPoint)
				return point.TxTime, nil
			}},
		},
	})

	reviewItemType := graphql.NewObject(graphql.ObjectConfig{
		Name: "ReviewItem",
		Fields: graphql.Fields{
			"id": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.ID, nil
			}},
			"type": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.Type, nil
			}},
			"priority": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.Priority, nil
			}},
			"reason": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.Reason, nil
			}},
			"nodeId": &graphql.Field{Type: graphql.ID, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				if item.NodeID == uuid.Nil {
					return nil, nil
				}
				return item.NodeID.String(), nil
			}},
			"nodeIds": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(graphql.ID))), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				out := make([]string, len(item.NodeIDs))
				for i, id := range item.NodeIDs {
					out[i] = id.String()
				}
				return out, nil
			}},
			"sourceId": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.SourceID, nil
			}},
			"action": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.Action, nil
			}},
			"text": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.Text, nil
			}},
			"createdAt": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.CreatedAt, nil
			}},
			"suggestedAction": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.Suggested, nil
			}},
			"confidence": &graphql.Field{Type: graphql.Float, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.Confidence, nil
			}},
			"status": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.Status, nil
			}},
			"owner": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.Owner, nil
			}},
			"decision": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.Decision, nil
			}},
			"note": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.Note, nil
			}},
			"recheckAt": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.RecheckAt, nil
			}},
			"reviewedAt": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.ReviewedAt, nil
			}},
			"escalated": &graphql.Field{Type: graphql.NewNonNull(graphql.Boolean), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.Escalated, nil
			}},
			"escalationLevel": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.EscalationLevel, nil
			}},
			"escalationReason": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.EscalationReason, nil
			}},
			"escalationAgeHours": &graphql.Field{Type: graphql.Float, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				item, _ := p.Source.(client.ReviewItem)
				return item.EscalationAgeHours, nil
			}},
		},
	})

	reviewDecisionType := graphql.NewObject(graphql.ObjectConfig{
		Name: "ReviewDecision",
		Fields: graphql.Fields{
			"eventId": &graphql.Field{Type: graphql.ID, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				decision, _ := p.Source.(client.ReviewDecision)
				if decision.EventID == uuid.Nil {
					return nil, nil
				}
				return decision.EventID.String(), nil
			}},
			"namespace": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				decision, _ := p.Source.(client.ReviewDecision)
				return decision.Namespace, nil
			}},
			"reviewId": &graphql.Field{Type: graphql.NewNonNull(graphql.ID), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				decision, _ := p.Source.(client.ReviewDecision)
				return decision.ReviewID, nil
			}},
			"status": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				decision, _ := p.Source.(client.ReviewDecision)
				return decision.Status, nil
			}},
			"owner": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				decision, _ := p.Source.(client.ReviewDecision)
				return decision.Owner, nil
			}},
			"decision": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				decision, _ := p.Source.(client.ReviewDecision)
				return decision.Decision, nil
			}},
			"note": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				decision, _ := p.Source.(client.ReviewDecision)
				return decision.Note, nil
			}},
			"recheckAt": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				decision, _ := p.Source.(client.ReviewDecision)
				return decision.RecheckAt, nil
			}},
			"txTime": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				decision, _ := p.Source.(client.ReviewDecision)
				return decision.TxTime, nil
			}},
		},
	})

	reviewEscalationGroupType := graphql.NewObject(graphql.ObjectConfig{
		Name: "ReviewEscalationGroup",
		Fields: graphql.Fields{
			"owner": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				group, _ := p.Source.(client.ReviewEscalationGroup)
				return group.Owner, nil
			}},
			"sourceId": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				group, _ := p.Source.(client.ReviewEscalationGroup)
				return group.SourceID, nil
			}},
			"type": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				group, _ := p.Source.(client.ReviewEscalationGroup)
				return group.Type, nil
			}},
			"escalationLevel": &graphql.Field{Type: graphql.NewNonNull(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				group, _ := p.Source.(client.ReviewEscalationGroup)
				return group.EscalationLevel, nil
			}},
			"count": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				group, _ := p.Source.(client.ReviewEscalationGroup)
				return group.Count, nil
			}},
			"maxPriority": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				group, _ := p.Source.(client.ReviewEscalationGroup)
				return group.MaxPriority, nil
			}},
			"maxAgeHours": &graphql.Field{Type: graphql.NewNonNull(graphql.Float), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				group, _ := p.Source.(client.ReviewEscalationGroup)
				return group.MaxAgeHours, nil
			}},
			"reviewIds": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(graphql.ID))), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				group, _ := p.Source.(client.ReviewEscalationGroup)
				return group.ReviewIDs, nil
			}},
		},
	})

	reviewEscalationDigestType := graphql.NewObject(graphql.ObjectConfig{
		Name: "ReviewEscalationDigest",
		Fields: graphql.Fields{
			"generatedAt": &graphql.Field{Type: graphql.DateTime, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				digest, _ := p.Source.(client.ReviewEscalationDigest)
				return digest.GeneratedAt, nil
			}},
			"note": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				digest, _ := p.Source.(client.ReviewEscalationDigest)
				return digest.Note, nil
			}},
			"totalEscalated": &graphql.Field{Type: graphql.NewNonNull(graphql.Int), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				digest, _ := p.Source.(client.ReviewEscalationDigest)
				return digest.TotalEscalated, nil
			}},
			"groups": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(reviewEscalationGroupType))), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				digest, _ := p.Source.(client.ReviewEscalationDigest)
				return digest.Groups, nil
			}},
		},
	})

	t.feedbackResultType = feedbackResultType
	t.feedbackEventType = feedbackEventType
	t.sourceTrustPointType = sourceTrustPointType
	t.reviewItemType = reviewItemType
	t.reviewDecisionType = reviewDecisionType
	t.reviewEscalationGroupType = reviewEscalationGroupType
	t.reviewEscalationDigestType = reviewEscalationDigestType
}
