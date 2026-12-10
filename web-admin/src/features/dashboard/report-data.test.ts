import { expect, test } from "bun:test";
import { summarizeOrders } from "./report-data";

test("groups by channel and currency and sums only paid amounts", () => {
  const rows = summarizeOrders([
    { channel: "alipay", currency: "CNY", status: "paid", amount: 9900 },
    { channel: "alipay", currency: "CNY", status: "pending", amount: 500 },
    { channel: "alipay", currency: "CNY", status: "failed", amount: 900 },
    { channel: "alipay", currency: "CNY", status: "closed", amount: 900 },
    { channel: "alipay", currency: "USD", status: "paid", amount: 1200 },
    { currency: "CNY", status: "pending", amount: 600 },
  ]);
  expect(rows).toEqual([
    { channel: "alipay", currency: "CNY", total: 4, paid: 1, pending: 1, failed: 1, closed: 1, paidAmount: 9900 },
    { channel: "alipay", currency: "USD", total: 1, paid: 1, pending: 0, failed: 0, closed: 0, paidAmount: 1200 },
    { channel: "", currency: "CNY", total: 1, paid: 0, pending: 1, failed: 0, closed: 0, paidAmount: 0 },
  ]);
  expect(summarizeOrders([])).toEqual([]);
});
