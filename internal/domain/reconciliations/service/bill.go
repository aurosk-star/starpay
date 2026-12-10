package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"payment-gateway/ent"
	"payment-gateway/ent/paymentorder"
	"payment-gateway/ent/reconciliationbillimport"
	"payment-gateway/ent/refund"
	reconciliationrepo "payment-gateway/internal/domain/reconciliations/repository"
)

const MaxBillBytes = 8 << 20

var ErrInvalidWeChatBill = errors.New("invalid WeChat trade bill")

type weChatBillRow struct {
	orderNo, tradeNo, merchantNo, status, currency, refundNo, channelRefundNo, refundStatus string
	amount                                                                                  int64
	at                                                                                      time.Time
	refundSucceededAt                                                                       *time.Time
}

func (s Service) ImportWeChatBill(ctx context.Context, accountID int, date string, data []byte, operator ...int) (*ent.ReconciliationBillImport, error) {
	if len(data) == 0 || len(data) > MaxBillBytes {
		return nil, ErrInvalidWeChatBill
	}
	if parsed, err := time.Parse(time.DateOnly, date); err != nil || parsed.Format(time.DateOnly) != date {
		return nil, ErrInvalidWeChatBill
	}
	account, err := s.client.ChannelAccount.Get(ctx, accountID)
	if err != nil {
		return nil, err
	}
	merchant, _ := account.Config["mch_id"].(string)
	if account.Channel != "wechat" || strings.TrimSpace(merchant) == "" {
		return nil, fmt.Errorf("%w: bound WeChat merchant account required", ErrInvalidWeChatBill)
	}
	rows, err := parseWeChatTradeBill(data, date, strings.TrimSpace(merchant))
	if err != nil {
		return nil, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	load := func(client *ent.Client) (*ent.ReconciliationBillImport, error) {
		return client.ReconciliationBillImport.Query().Where(reconciliationbillimport.ChannelAccountID(accountID),
			reconciliationbillimport.BillDate(date), reconciliationbillimport.FileDigest(digest)).Only(ctx)
	}
	if previous, err := load(s.client); !ent.IsNotFound(err) {
		return previous, err
	}
	actor := 0
	if len(operator) > 0 {
		actor = operator[0]
	}
	// The import and its evidence commit together. Retrying the full transaction
	// lets a concurrent callback or import commit its unique discrepancy first.
	for attempt := 0; attempt < 2; attempt++ {
		imported, err := s.persistWeChatBill(ctx, accountID, actor, date, digest, rows)
		if err == nil || !ent.IsConstraintError(err) {
			return imported, err
		}
		if previous, findErr := load(s.client); findErr == nil {
			return previous, nil
		}
	}
	return nil, errors.New("trade bill import conflicted with a concurrent update")
}

func (s Service) ListBillImports(ctx context.Context, accountID int, from, to string) ([]*ent.ReconciliationBillImport, error) {
	start, startErr := time.Parse(time.DateOnly, from)
	end, endErr := time.Parse(time.DateOnly, to)
	if accountID <= 0 || startErr != nil || endErr != nil || end.Before(start) || end.After(start.AddDate(0, 0, 30)) {
		return nil, ErrInvalidWeChatBill
	}
	return s.client.ReconciliationBillImport.Query().Where(
		reconciliationbillimport.ChannelAccountID(accountID),
		reconciliationbillimport.BillDateGTE(from), reconciliationbillimport.BillDateLTE(to),
	).Order(ent.Desc(reconciliationbillimport.FieldBillDate, reconciliationbillimport.FieldID)).All(ctx)
}

func (s Service) persistWeChatBill(ctx context.Context, accountID, operatorID int, date, digest string, rows []weChatBillRow) (*ent.ReconciliationBillImport, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	count := 0
	for _, row := range rows {
		discrepancy, err := s.compareBillRow(ctx, tx.Client(), accountID, date, digest, row)
		if err != nil {
			return nil, err
		}
		if discrepancy {
			count++
		}
	}
	imported, err := tx.ReconciliationBillImport.Create().SetChannelAccountID(accountID).
		SetBillDate(date).SetFileDigest(digest).SetRowCount(len(rows)).
		SetDiscrepancyCount(count).SetOperatorID(operatorID).Save(ctx)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return imported.Unwrap(), nil
}

func (s Service) compareBillRow(ctx context.Context, client *ent.Client, accountID int, date, digest string, row weChatBillRow) (bool, error) {
	order, err := client.PaymentOrder.Query().Where(paymentorder.GatewayOrderNo(row.orderNo)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return false, err
	}
	orderID, localStatus := 0, "missing"
	kind := "bill_order_missing"
	trade := row.tradeNo
	if row.isRefund() {
		trade = row.channelRefundNo
		kind = "bill_refund_missing"
		if row.refundStatus != "SUCCESS" {
			kind = "bill_refund_unconfirmed"
		}
		if trade == "" {
			trade = row.refundNo
		}
		if trade == "" {
			trade = row.tradeNo
		}
	}
	if order != nil {
		orderID, localStatus = order.ID, order.Status
		switch {
		case order.ChannelAccountID != accountID || order.Channel != "wechat":
			kind = "bill_account_mismatch"
		case row.isRefund() && row.refundStatus != "SUCCESS":
			// An issued bill records the refund status as of publication; an
			// unconfirmed row is evidence to query, not proof of refunded funds.
		case row.isRefund():
			refundQuery := client.Refund.Query().Where(refund.PaymentOrderID(order.ID), refund.ChannelAccountID(accountID))
			switch {
			case row.channelRefundNo != "" && row.refundNo != "":
				refundQuery.Where(refund.Or(refund.ChannelRefundNo(row.channelRefundNo), refund.RefundNo(row.refundNo)))
			case row.channelRefundNo != "":
				refundQuery.Where(refund.ChannelRefundNo(row.channelRefundNo))
			case row.refundNo != "":
				refundQuery.Where(refund.RefundNo(row.refundNo))
			}
			var item *ent.Refund
			var err error
			if row.channelRefundNo != "" || row.refundNo != "" {
				item, err = refundQuery.Only(ctx)
				if err != nil && !ent.IsNotFound(err) {
					return false, err
				}
			}
			if item != nil {
				if item.Amount == row.amount && item.Currency == row.currency && item.Status == "succeeded" &&
					(item.ChannelRefundNo == "" || item.ChannelRefundNo == row.channelRefundNo) {
					return false, nil
				}
				kind = "bill_refund_mismatch"
			}
		case order.Amount != row.amount || order.Currency != row.currency:
			kind = "bill_amount_mismatch"
		case order.Status == "closed":
			kind = DiscrepancyClosedButPaid
		case order.Status != "paid":
			kind = "bill_payment_status_mismatch"
		case order.ChannelTradeNo != row.tradeNo:
			kind = "bill_trade_mismatch"
		default:
			return false, nil
		}
	}
	identity := fmt.Sprintf("account:%d:trade:%s:%s", accountID, trade, kind)
	channel := "wechat"
	snapshot := map[string]any{"bill_date": date, "file_digest": digest, "wechat_trade_no": row.tradeNo,
		"merchant_refund_no": row.refundNo, "wechat_refund_no": row.channelRefundNo}
	var paidAt *time.Time
	providerStatus := "refunded"
	if row.status == "SUCCESS" {
		paidAt = &row.at
		providerStatus = "paid"
	} else {
		snapshot["wechat_refund_status"] = row.refundStatus
		if row.refundSucceededAt != nil {
			snapshot["wechat_refund_succeeded_at"] = row.refundSucceededAt
		}
		switch row.refundStatus {
		case "PROCESSING", "CHANGE":
			providerStatus = strings.ToLower(row.refundStatus)
		case "FAIL":
			providerStatus = "failed"
		}
	}
	_, err = reconciliationrepo.New(client).RecordDiscrepancy(ctx, reconciliationrepo.DiscrepancyInput{
		PaymentOrderID: orderID, GatewayOrderNo: row.orderNo, IdentityKey: identity, Channel: &channel,
		ChannelAccountID: &accountID, ChannelTradeNo: &trade, Kind: kind, Source: "bill",
		LocalOrderStatus: localStatus, ProviderStatus: providerStatus, ObservedAt: s.now(),
		ProviderPaidAt: paidAt, ReportedAmount: &row.amount, ReportedCurrency: &row.currency, ProviderSnapshot: snapshot,
	})
	return err == nil, err
}

func (r weChatBillRow) isRefund() bool {
	return r.status == "REFUND" || r.status == "REVOKED"
}

var weChatBillTotalColumns = []struct{ total, detail string }{
	{"应结订单总金额", "应结订单金额"},
	{"退款总金额", "退款金额"},
	{"充值券退款总金额", "充值券退款金额"},
	{"订单总金额", "订单金额"},
	{"申请退款总金额", "申请退款金额"},
}

func parseWeChatTradeBill(data []byte, date, merchant string) ([]weChatBillRow, error) {
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return nil, ErrInvalidWeChatBill
	}
	columns := make(map[string]int, len(header))
	for i, label := range header {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		if _, exists := columns[label]; exists {
			return nil, fmt.Errorf("%w: duplicate column %s", ErrInvalidWeChatBill, label)
		}
		columns[label] = i
	}
	for _, name := range []string{"交易时间", "商户号", "微信订单号", "商户订单号", "交易状态", "货币种类", "应结订单金额", "订单金额"} {
		if _, ok := columns[name]; !ok {
			return nil, fmt.Errorf("%w: missing column %s", ErrInvalidWeChatBill, name)
		}
	}
	var rows []weChatBillRow
	var sums [5]int64
	location := time.FixedZone("CST", 8*60*60)
	for {
		values, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%w: missing bill totals", ErrInvalidWeChatBill)
		}
		if err != nil {
			return nil, ErrInvalidWeChatBill
		}
		if len(values) == 0 {
			return nil, ErrInvalidWeChatBill
		}
		if strings.TrimSpace(values[0]) == "总交易单数" {
			totals, err := reader.Read()
			if err != nil || len(totals) != len(values) {
				return nil, ErrInvalidWeChatBill
			}
			_, hasRefundColumns := columns["退款状态"]
			if err := validateWeChatBillTotals(values, totals, len(rows), sums, hasRefundColumns); err != nil {
				return nil, err
			}
			if _, err := reader.Read(); !errors.Is(err, io.EOF) {
				return nil, ErrInvalidWeChatBill
			}
			return rows, nil
		}
		if len(values) != len(header) || len(rows) >= 20000 {
			return nil, ErrInvalidWeChatBill
		}
		get := func(name string) string {
			if i, ok := columns[name]; ok {
				return strings.TrimPrefix(strings.TrimSpace(values[i]), "`")
			}
			return ""
		}
		var amounts [5]int64
		for i, column := range weChatBillTotalColumns {
			if _, ok := columns[column.detail]; !ok {
				continue
			}
			amount, err := parseBillYuan(get(column.detail))
			if err != nil || amount > math.MaxInt64-sums[i] {
				return nil, fmt.Errorf("%w: invalid %s on row %d", ErrInvalidWeChatBill, column.detail, len(rows)+2)
			}
			amounts[i] = amount
			sums[i] += amount
		}
		row := weChatBillRow{orderNo: get("商户订单号"), tradeNo: get("微信订单号"), merchantNo: get("商户号"),
			status: get("交易状态"), currency: get("货币种类"), refundNo: weChatBillRefundID(get("商户退款单号")), channelRefundNo: weChatBillRefundID(get("微信退款单号"))}
		row.at, err = time.ParseInLocation(time.DateTime, get("交易时间"), location)
		if err != nil || row.merchantNo != merchant || row.orderNo == "" || row.tradeNo == "" || row.currency != "CNY" {
			return nil, fmt.Errorf("%w: invalid date, merchant or transaction on row %d", ErrInvalidWeChatBill, len(rows)+2)
		}
		switch row.status {
		case "SUCCESS":
			if row.at.Format(time.DateOnly) != date || amounts[3] <= 0 {
				return nil, fmt.Errorf("%w: payment date differs from bill date", ErrInvalidWeChatBill)
			}
			row.amount = amounts[3]
		case "REFUND", "REVOKED":
			for _, name := range []string{"微信退款单号", "商户退款单号", "退款金额", "申请退款金额", "退款状态"} {
				if _, ok := columns[name]; !ok {
					return nil, fmt.Errorf("%w: missing column %s", ErrInvalidWeChatBill, name)
				}
			}
			row.refundStatus = get("退款状态")
			switch row.refundStatus {
			case "SUCCESS", "PROCESSING", "FAIL", "CHANGE":
			default:
				return nil, fmt.Errorf("%w: unsupported refund status %q", ErrInvalidWeChatBill, row.refundStatus)
			}
			// REFUND exports have a separate initiation timestamp. ALL exports
			// report the initiation time in the transaction time column.
			if requestedAt := get("退款申请时间"); requestedAt != "" {
				row.at, err = time.ParseInLocation(time.DateTime, requestedAt, location)
			}
			if err != nil || row.at.Format(time.DateOnly) != date {
				return nil, fmt.Errorf("%w: refund initiation date differs from bill date", ErrInvalidWeChatBill)
			}
			if succeededAt := get("退款成功时间"); succeededAt != "" {
				at, err := time.ParseInLocation(time.DateTime, succeededAt, location)
				if err != nil {
					return nil, fmt.Errorf("%w: invalid refund success timestamp on row %d", ErrInvalidWeChatBill, len(rows)+2)
				}
				row.refundSucceededAt = &at
			}
			row.amount = amounts[4]
			if row.amount <= 0 {
				return nil, fmt.Errorf("%w: invalid refund amount on row %d", ErrInvalidWeChatBill, len(rows)+2)
			}
		default:
			return nil, fmt.Errorf("%w: unsupported trade status %q", ErrInvalidWeChatBill, row.status)
		}
		rows = append(rows, row)
	}
}

func weChatBillRefundID(value string) string {
	if value == "0" {
		return ""
	}
	return value
}

func validateWeChatBillTotals(header, values []string, rowCount int, sums [5]int64, hasRefundColumns bool) error {
	columns := make(map[string]string, len(header))
	for i, key := range header {
		key = strings.TrimSpace(key)
		if _, exists := columns[key]; exists {
			return ErrInvalidWeChatBill
		}
		columns[key] = strings.TrimPrefix(strings.TrimSpace(values[i]), "`")
	}
	count, err := parseBillYuan(columns["总交易单数"])
	if err != nil || count != int64(rowCount)*100 {
		return fmt.Errorf("%w: detail count differs from bill totals", ErrInvalidWeChatBill)
	}
	if _, err := parseBillYuan(columns["手续费总金额"]); err != nil {
		return fmt.Errorf("%w: invalid total service fees", ErrInvalidWeChatBill)
	}
	if len(columns) != 7 && (hasRefundColumns || len(columns) != 4) {
		return ErrInvalidWeChatBill
	}
	for i, column := range weChatBillTotalColumns {
		if len(columns) == 4 && i != 0 && i != 3 {
			continue
		}
		amount, err := parseBillYuan(columns[column.total])
		if err != nil || amount != sums[i] {
			return fmt.Errorf("%w: detail amounts differ from %s", ErrInvalidWeChatBill, column.total)
		}
	}
	return nil
}

func parseBillYuan(value string) (int64, error) {
	whole, fraction, _ := strings.Cut(value, ".")
	if whole == "" || len(fraction) > 2 || strings.Trim(whole+fraction, "0123456789") != "" {
		return 0, ErrInvalidWeChatBill
	}
	return strconv.ParseInt(whole+fraction+strings.Repeat("0", 2-len(fraction)), 10, 64)
}
