import type { PaymentOrder, PaymentOrderStatus } from "@/features/orders/types";

type ReportOrder = Pick<PaymentOrder, "channel" | "currency" | "status" | "amount">;

export type ChannelReport = Record<PaymentOrderStatus, number> & {
  channel: string;
  currency: string;
  total: number;
  paidAmount: number;
};

export function summarizeOrders(orders: readonly ReportOrder[]): ChannelReport[] {
  const groups = new Map<string, ChannelReport>();
  for (const order of orders) {
    const channel = order.channel ?? "";
    const currency = order.currency.toUpperCase();
    const key = JSON.stringify([channel, currency]);
    let group = groups.get(key);
    if (!group) {
      group = { channel, currency, total: 0, paid: 0, pending: 0, failed: 0, closed: 0, paidAmount: 0 };
      groups.set(key, group);
    }
    group.total += 1;
    group[order.status] += 1;
    if (order.status === "paid") group.paidAmount += order.amount;
  }
  return [...groups.values()];
}
