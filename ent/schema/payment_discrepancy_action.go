package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type PaymentDiscrepancyAction struct{ ent.Schema }

func (PaymentDiscrepancyAction) Fields() []ent.Field {
	return []ent.Field{
		field.Int("payment_discrepancy_id"),
		field.String("operation_id"),
		field.Int("operator_id"),
		field.String("action"),
		field.String("reason"),
		field.Bool("merchant_confirmation").Default(false),
		field.String("refund_no").Optional(),
		field.String("channel_refund_no").Optional(),
		field.String("from_status"),
		field.String("to_status"),
		field.Int("from_version"),
		field.Int("to_version"),
		field.JSON("evidence", map[string]any{}).Optional(),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

func (PaymentDiscrepancyAction) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("payment_discrepancy_id", "operation_id").Unique(),
		index.Fields("payment_discrepancy_id", "created_at"),
		index.Fields("operator_id", "created_at"),
	}
}
