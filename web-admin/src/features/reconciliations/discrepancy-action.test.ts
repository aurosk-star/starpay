import { expect, test } from "bun:test";
import { discrepancyRefundFields } from "./discrepancy-action";

test("only refund resolution submits refund evidence", () => {
  const fields = {
    refund_no: "refund-1",
    channel_refund_no: "external-1",
    refund_amount: 9900,
    refund_currency: "CNY",
  };
  expect(discrepancyRefundFields("review", fields)).toEqual({});
  expect(discrepancyRefundFields("claim_refund", fields)).toEqual({});
  expect(discrepancyRefundFields("confirm_fulfillment", fields)).toEqual({});
  expect(discrepancyRefundFields("resolve_fulfillment", fields)).toEqual({});
  expect(discrepancyRefundFields("resolve_refund", fields)).toEqual(fields);
});
