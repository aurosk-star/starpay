package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PaymentDiscrepancy records verified provider-side payments that conflict
// with the gateway's local order state. It never initiates a financial action.
type PaymentDiscrepancy struct {
	ent.Schema
}

func (PaymentDiscrepancy) Fields() []ent.Field {
	return []ent.Field{
		field.Int("payment_order_id"),
		field.String("gateway_order_no"),
		field.String("identity_key").Unique(),
		field.Int("version").Default(1),
		field.Int("claimed_by").Optional().Nillable(),
		field.String("resolution_path").Optional(),
		field.String("refund_no").Optional(),
		field.String("channel_refund_no").Optional(),
		field.String("channel").Optional().Nillable(),
		field.Int("channel_account_id").Optional().Nillable(),
		field.String("channel_trade_no").Optional().Nillable(),
		field.String("kind"),
		field.String("status").Default("open"),
		field.String("source"),
		field.String("local_order_status"),
		field.String("provider_status"),
		field.Time("observed_at").Default(time.Now),
		field.Time("provider_paid_at").Optional().Nillable(),
		field.Int64("reported_amount").Optional().Nillable(),
		field.String("reported_currency").Optional().Nillable(),
		field.JSON("provider_snapshot", map[string]any{}).Optional(),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

func (PaymentDiscrepancy) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("channel_account_id", "channel_trade_no", "kind").Unique(),
		index.Fields("status", "observed_at"),
		index.Fields("payment_order_id", "observed_at"),
		index.Fields("gateway_order_no"),
	}
}
