package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// WebhookDeliveryRetry is an append-only audit record for an operator retry.
type WebhookDeliveryRetry struct {
	ent.Schema
}

func (WebhookDeliveryRetry) Fields() []ent.Field {
	return []ent.Field{
		field.Int("webhook_delivery_id"),
		field.Int("operator_id"),
		field.String("reason"),
		field.JSON("previous_result", map[string]any{}),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

func (WebhookDeliveryRetry) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("webhook_delivery_id", "created_at"),
		index.Fields("operator_id", "created_at"),
	}
}
