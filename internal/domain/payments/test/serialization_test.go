package paymentstest

import (
	"encoding/json"
	"strings"
	"testing"

	paymentsvc "payment-gateway/internal/domain/payments/service"
)

func TestPaymentResultDoesNotSerializeProviderRaw(t *testing.T) {
	result := paymentsvc.PaymentResult{
		Status:  "pending",
		Channel: "alipay",
		Raw:     map[string]any{"internal_field": "provider-secret"},
	}

	payload, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal payment result: %v", err)
	}
	if strings.Contains(string(payload), "raw") || strings.Contains(string(payload), "provider-secret") {
		t.Fatalf("payment result leaked provider raw payload: %s", payload)
	}
}
