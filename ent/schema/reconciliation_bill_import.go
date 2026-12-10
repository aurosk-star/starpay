package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type ReconciliationBillImport struct{ ent.Schema }

func (ReconciliationBillImport) Fields() []ent.Field {
	return []ent.Field{
		field.Int("channel_account_id"),
		field.String("bill_date"),
		field.String("file_digest"),
		field.Int("row_count"),
		field.Int("discrepancy_count"),
		field.Int("operator_id").Optional(),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

func (ReconciliationBillImport) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("channel_account_id", "bill_date", "file_digest").Unique(),
	}
}
