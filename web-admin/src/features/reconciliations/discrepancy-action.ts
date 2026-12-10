type RefundEvidence = {
  refund_no: string;
  channel_refund_no: string;
  refund_amount: number;
  refund_currency: string;
};

export function discrepancyRefundFields(action: string, fields: RefundEvidence) {
  return action === "resolve_refund" ? fields : {};
}
