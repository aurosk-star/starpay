package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PaymentCloseCheck schedules provider queries after an order has been closed
// locally. It keeps legacy orders with incomplete provider binding visible.
type PaymentCloseCheck struct {
	ent.Schema
}

func (PaymentCloseCheck) Fields() []ent.Field {
	return []ent.Field{
		field.Int("payment_order_id").Unique(),
		field.String("gateway_order_no"),
		field.String("channel").Optional().Nillable(),
		field.Int("channel_account_id").Optional().Nillable(),
		field.String("close_source"),
		field.String("status").Default("pending"),
		field.Int("attempt_count").Default(0),
		field.Time("next_attempt_at").Optional().Nillable(),
		field.Time("last_attempt_at").Optional().Nillable(),
		field.String("last_provider_status").Optional(),
		field.String("last_error").Optional(),
		field.JSON("provider_snapshot", map[string]any{}).Optional(),
		field.Time("resolved_at").Optional().Nillable(),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

func (PaymentCloseCheck) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("status", "next_attempt_at"),
		index.Fields("channel", "channel_account_id"),
		index.Fields("updated_at"),
	}
}
