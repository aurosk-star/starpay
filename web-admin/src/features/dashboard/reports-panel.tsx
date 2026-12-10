import { Link } from "@tanstack/react-router";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";

import { createDataTable, type DataTableColumn } from "@/components/data-table";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import type { PaymentOrder } from "@/features/orders/types";
import { formatMinorAmount } from "@/lib/money";
import { summarizeOrders, type ChannelReport } from "./report-data";

const ReportsTable = createDataTable<ChannelReport>();

export function ReportsPanel({ orders, total, loading, hasError }: {
  orders: PaymentOrder[];
  total: number;
  loading: boolean;
  hasError: boolean;
}) {
  const { t } = useTranslation();
  const rows = useMemo(() => summarizeOrders(orders), [orders]);
  const columns = useMemo<DataTableColumn<ChannelReport>[]>(() => [
    {
      accessorKey: "channel",
      header: t("orders.table.channel"),
      cell: ({ row }) => {
        const { channel } = row.original;
        return channel ? t(`channels.${channel}`, { defaultValue: channel }) : t("orders.edit.noChannel");
      },
    },
    { accessorKey: "currency", header: t("orders.fields.currency") },
    { accessorKey: "total", header: t("home.reports.totalOrders") },
    { accessorKey: "paid", header: t("orders.status.paid") },
    { accessorKey: "pending", header: t("orders.status.pending") },
    { accessorKey: "failed", header: t("orders.status.failed") },
    { accessorKey: "closed", header: t("orders.status.closed") },
    {
      accessorKey: "paidAmount",
      header: t("home.reports.paidAmount"),
      cell: ({ row }) => <span className="tabular-nums">{formatMinorAmount(row.original.paidAmount, row.original.currency)}</span>,
    },
  ], [t]);

  return (
    <Card className="min-w-0">
      <CardHeader className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex flex-col gap-1.5">
          <CardTitle>{t("home.reports.title")}</CardTitle>
          <CardDescription>
            {loading ? t("common.loading") : !hasError && t("home.reports.scope", { count: orders.length, total })}
          </CardDescription>
        </div>
        <Button variant="outline" size="sm" asChild>
          <Link to="/orders">{t("home.openOrders")}</Link>
        </Button>
      </CardHeader>
      <CardContent>
        {hasError ? (
          <Alert variant="destructive">
            <AlertDescription>{t("home.reports.loadFailed")}</AlertDescription>
          </Alert>
        ) : (
          <ReportsTable
            columns={columns}
            data={rows}
            loading={loading}
            loadingText={t("common.loading")}
            emptyText={t("orders.empty")}
            pagination={rows.length > 10 ? undefined : false}
          />
        )}
      </CardContent>
    </Card>
  );
}
