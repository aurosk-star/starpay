package reconciliationstest

import (
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	_ "github.com/lib/pq"

	"payment-gateway/ent/enttest"
	"payment-gateway/ent/paymentdiscrepancy"
	"payment-gateway/ent/reconciliationbillimport"
	appsvc "payment-gateway/internal/domain/apps/service"
	channelrepo "payment-gateway/internal/domain/channels/repository"
	ordersvc "payment-gateway/internal/domain/orders/service"
	reconciliationsvc "payment-gateway/internal/domain/reconciliations/service"
	webhooksvc "payment-gateway/internal/domain/webhooks/service"
)

func TestPostgresConcurrentWeChatBillImportDeduplicates(t *testing.T) {
	dsn := os.Getenv("STARPAY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set STARPAY_TEST_POSTGRES_DSN to an isolated PostgreSQL test database")
	}
	ctx := t.Context()
	client := enttest.Open(t, dialect.Postgres, dsn)
	defer client.Close()
	appID := fmt.Sprintf("bill_concurrent_%d", time.Now().UnixNano())
	if _, err := appsvc.New(client).CreateApp(ctx, appsvc.ManageAppInput{AppID: appID, Name: appID, Status: "enabled", NotifyURL: "https://merchant.example.com/webhooks"}); err != nil {
		t.Fatal(err)
	}
	account, err := channelrepo.New(client).Create(ctx, channelrepo.CreateChannelAccountInput{
		Channel: "wechat", Name: "WeChat", Enabled: true, Env: "sandbox", Config: map[string]any{"mch_id": "1234567890"},
	})
	if err != nil {
		t.Fatal(err)
	}
	expiresAt := time.Now().Add(time.Hour)
	order, err := ordersvc.New(client, ordersvc.WithWebhookService(webhooksvc.New(client))).CreateOrder(ctx, ordersvc.ManageOrderInput{
		AppID: appID, MerchantOrderNo: appID, Subject: "Test", Amount: 9900, Currency: "CNY", Channel: "wechat", PayMethod: "wechat", ExpiresAt: &expiresAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	closedAt := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	if _, err := client.PaymentOrder.UpdateOneID(order.ID).SetChannelAccountID(account.ID).SetProviderOrderNo(order.GatewayOrderNo).
		SetStatus("closed").SetClosedAt(closedAt).Save(ctx); err != nil {
		t.Fatal(err)
	}
	billDate := closedAt.Format(time.DateOnly)
	bill := []byte("交易时间,商户号,微信订单号,商户订单号,交易状态,货币种类,应结订单金额,订单金额\n" +
		"`" + billDate + " 10:00:00,`1234567890,`wx_concurrent,`" + order.GatewayOrderNo + ",`SUCCESS,`CNY,`95.00,`99.00\n" +
		wechatSuccessTotals + "`1,`95.00,`0.00,`99.00\n")
	service := reconciliationsvc.New(client)
	start := make(chan struct{})
	results := make(chan error, 2)
	var group sync.WaitGroup
	for range 2 {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			_, err := service.ImportWeChatBill(ctx, account.ID, billDate, bill)
			results <- err
		}()
	}
	close(start)
	group.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatalf("concurrent ImportWeChatBill() error = %v", err)
		}
	}
	imports, err := client.ReconciliationBillImport.Query().Where(reconciliationbillimport.ChannelAccountID(account.ID), reconciliationbillimport.BillDate(billDate)).Count(ctx)
	if err != nil || imports != 1 {
		t.Fatalf("bill import rows=%d err=%v, want one", imports, err)
	}
	discrepancies, err := client.PaymentDiscrepancy.Query().Where(paymentdiscrepancy.PaymentOrderID(order.ID)).Count(ctx)
	if err != nil || discrepancies != 1 {
		t.Fatalf("discrepancy rows=%d err=%v, want one", discrepancies, err)
	}
}
