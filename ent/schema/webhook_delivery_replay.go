package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type WebhookDeliveryReplay struct {
	ent.Schema
}

func (WebhookDeliveryReplay) Fields() []ent.Field {
	return []ent.Field{
		field.Int("webhook_delivery_id").Immutable(),
		field.Int("operator_id").Immutable(),
		field.String("operation_id").Immutable(),
		field.String("reason").Immutable(),
		field.JSON("previous_result", map[string]any{}).Immutable(),
		field.String("status").Default("processing"),
		field.Int("last_status_code").Optional(),
		field.String("last_response_body").Optional(),
		field.String("last_error").Optional(),
		field.Time("completed_at").Optional().Nillable(),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

func (WebhookDeliveryReplay) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("webhook_delivery_id", "operation_id").Unique(),
		index.Fields("webhook_delivery_id", "created_at"),
	}
}
