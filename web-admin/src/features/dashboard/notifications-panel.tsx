import { AlertTriangle } from "lucide-react";
import { Link } from "@tanstack/react-router";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

import { createDataTable, type DataTableColumn } from "@/components/data-table";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Field, FieldLabel } from "@/components/ui/field";
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { MonitoringOverview } from "@/features/monitoring/api";
import { listWebhookDeliveries } from "@/features/webhooks/api";
import type { ListWebhookDeliveriesResponse, WebhookDelivery } from "@/features/webhooks/types";
import { webhookStatusVariant } from "@/features/webhooks/utils";
import { formatDateTime } from "@/lib/date";

const DeliveriesTable = createDataTable<WebhookDelivery>();
const pageSize = 10;
const statuses = ["all", "failed", "pending", "succeeded"] as const;

type DeliveryPage =
  | { status: "loading" }
  | { status: "failed" }
  | { status: "ready"; result: ListWebhookDeliveriesResponse };

export function NotificationsPanel({ accessToken, monitoring, monitoringLoading, refreshVersion }: {
  accessToken: string;
  monitoring: MonitoringOverview | null;
  monitoringLoading: boolean;
  refreshVersion: number;
}) {
  const { t } = useTranslation();
  const [filter, setFilter] = useState<string>("all");
  const [page, setPage] = useState(1);
  const [deliveryPage, setDeliveryPage] = useState<DeliveryPage>({ status: "loading" });

  useEffect(() => {
    let active = true;
    setDeliveryPage({ status: "loading" });
    void listWebhookDeliveries(accessToken, {
      status: filter === "all" ? undefined : filter,
      page,
      page_size: pageSize,
    }).then((result) => {
      if (!active) return;
      const lastPage = Math.max(1, Math.ceil(result.total / pageSize));
      if (page > lastPage) {
        setPage(lastPage);
        return;
      }
      setDeliveryPage({ status: "ready", result });
    }).catch(() => {
      if (active) setDeliveryPage({ status: "failed" });
    });
    return () => { active = false; };
  }, [accessToken, filter, page, refreshVersion]);

  const columns = useMemo<DataTableColumn<WebhookDelivery>[]>(() => [
    {
      accessorKey: "delivery_no",
      header: t("webhooks.table.deliveryNo"),
      cell: ({ row }) => (
        <Link
          to="/webhooks/$deliveryId"
          params={{ deliveryId: String(row.original.id) }}
          className="font-mono text-xs underline-offset-4 hover:underline focus-visible:underline"
        >
          {row.original.delivery_no}
        </Link>
      ),
    },
    { accessorKey: "event_type", header: t("webhooks.table.eventType") },
    { accessorKey: "app_id", header: t("webhooks.table.app") },
    {
      accessorKey: "status",
      header: t("webhooks.table.status"),
      cell: ({ row }) => (
        <Badge variant={webhookStatusVariant(row.original.status)}>
          {t(`webhooks.status.${row.original.status}`)}
        </Badge>
      ),
    },
    { accessorKey: "attempt_count", header: t("webhooks.table.attempts") },
    {
      accessorKey: "created_at",
      header: t("webhooks.detail.createdAt"),
      cell: ({ row }) => formatDateTime(row.original.created_at),
    },
  ], [t]);
  const result = deliveryPage.status === "ready" ? deliveryPage.result : null;

  return (
    <>
      <RecoveryAlerts monitoring={monitoring} loading={monitoringLoading} />
      <Card className="min-w-0">
        <CardHeader>
          <CardTitle>{t("home.notifications.title")}</CardTitle>
          <CardDescription>{t("home.notifications.description")}</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <Field className="max-w-56">
            <FieldLabel htmlFor="notification-status">{t("webhooks.filter.status")}</FieldLabel>
            <Select value={filter} onValueChange={(status) => {
              setFilter(status);
              setPage(1);
            }}>
              <SelectTrigger id="notification-status" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  {statuses.map((status) => (
                    <SelectItem key={status} value={status}>
                      {status === "all" ? t("common.all") : t(`webhooks.status.${status}`)}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
          </Field>
          {deliveryPage.status === "failed" ? (
            <Alert variant="destructive">
              <AlertDescription>{t("webhooks.loadFailed")}</AlertDescription>
            </Alert>
          ) : (
            <DeliveriesTable
              columns={columns}
              data={result?.items ?? []}
              loading={deliveryPage.status === "loading"}
              loadingText={t("common.loading")}
              emptyText={t("home.empty.webhooks")}
              pageSize={pageSize}
              pagination={false}
            />
          )}
          {result && result.total > pageSize && (
            <div className="flex flex-wrap items-center justify-end gap-2">
              <p role="status" className="me-2 text-sm text-muted-foreground">
                {t("home.notifications.page", { page, pages: Math.ceil(result.total / pageSize), total: result.total })}
              </p>
              <Button variant="outline" size="sm" disabled={page === 1} onClick={() => setPage(page - 1)}>
                {t("dataTable.previous")}
              </Button>
              <Button variant="outline" size="sm" disabled={page * pageSize >= result.total} onClick={() => setPage(page + 1)}>
                {t("dataTable.next")}
              </Button>
            </div>
          )}
        </CardContent>
      </Card>
    </>
  );
}

function RecoveryAlerts({ monitoring, loading }: { monitoring: MonitoringOverview | null; loading: boolean }) {
  const { t } = useTranslation();
  const recovery = monitoring?.recovery;
  const overdue = recovery?.accounts.reduce((total, item) => total + item.overdue_discrepancies, 0) ?? 0;
  const manual = recovery?.accounts.reduce((total, item) => total + item.manual_close_checks, 0) ?? 0;
  const unavailable = !recovery || Boolean(recovery.error);
  const hasAlerts = !unavailable && (recovery.failed_webhooks > 0 || recovery.expired_webhook_leases > 0 || overdue > 0 || manual > 0);

  return (
    <Alert variant={hasAlerts ? "destructive" : "default"} role="status">
      {hasAlerts && <AlertTriangle />}
      <AlertTitle>{t("home.notifications.recoveryTitle")}</AlertTitle>
      <AlertDescription>
        {loading ? (
          <p>{t("common.loading")}</p>
        ) : unavailable ? (
          <p>{t("home.recovery.unavailable")}</p>
        ) : hasAlerts ? (
          <>
            <p>{t("home.notifications.recoverySummary", {
              failed: recovery.failed_webhooks,
              expired: recovery.expired_webhook_leases,
              overdue,
              manual,
            })}</p>
            <div className="flex flex-wrap gap-2">
              {(overdue > 0 || manual > 0) && (
                <>
                  {overdue > 0 && (
                    <Button asChild size="sm" variant="outline">
                      <Link to="/reconciliations/discrepancies">{t("discrepancies.title")}</Link>
                    </Button>
                  )}
                  {manual > 0 && (
                    <Button asChild size="sm" variant="outline">
                      <Link to="/reconciliations">{t("reconciliations.closeChecks.title")}</Link>
                    </Button>
                  )}
                </>
              )}
            </div>
          </>
        ) : (
          <p>{t("home.notifications.noAlerts")}</p>
        )}
      </AlertDescription>
    </Alert>
  );
}
