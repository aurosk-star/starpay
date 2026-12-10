import { useEffect, useMemo, useState } from "react";
import { useParams } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { RotateCcw } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfigDrawer } from "@/components/config-drawer";
import { Header } from "@/components/layout/header";
import { Main } from "@/components/layout/main";
import { PageHeader } from "@/components/page-header";
import { ProfileDropdown } from "@/components/profile-dropdown";
import { Search } from "@/components/search";
import { ThemeSwitch } from "@/components/theme-switch";
import {
  DetailCard,
  DetailSkeleton,
  DetailTable,
  ReadOnlyBlock,
} from "@/components/detail";
import { useAuthStore } from "@/features/auth/store";
import { APIError } from "@/lib/api";
import { formatDateTime } from "@/lib/date";

import { getWebhookDelivery } from "./api";
import { formatWebhookEventType } from "./event-types";
import { RetryDeliveryDialog } from "./retry-delivery-dialog";
import type {
  WebhookDelivery,
  WebhookDeliveryReplay,
  WebhookDeliveryRetry,
} from "./types";
import { webhookStatusVariant } from "./utils";

export function WebhookDetailPage() {
  const { t } = useTranslation();
  const { deliveryId } = useParams({ from: "/webhooks/$deliveryId" });
  const accessToken = useAuthStore((state) => state.accessToken);
  const [delivery, setDelivery] = useState<WebhookDelivery | null>(null);
  const [loading, setLoading] = useState(true);
  const [action, setAction] = useState<"retry" | "replay" | null>(null);
  const [retries, setRetries] = useState<WebhookDeliveryRetry[]>([]);
  const [replays, setReplays] = useState<WebhookDeliveryReplay[]>([]);
  const [canReplay, setCanReplay] = useState(false);
  const [eventPublicID, setEventPublicID] = useState("");

  const overviewRows = useMemo<Array<[string, string]>>(
    () =>
      delivery
        ? [
            [t("webhooks.detail.deliveryNo"), delivery.delivery_no],
            [t("webhooks.detail.eventId"), eventPublicID || "-"],
            [
              t("webhooks.detail.eventType"),
              formatWebhookEventType(delivery.event_type, t),
            ],
            [t("webhooks.detail.app"), delivery.app_id],
            [t("webhooks.detail.orderNo"), delivery.gateway_order_no],
            [t("webhooks.detail.targetUrl"), delivery.target_url],
          ]
        : [],
    [delivery, eventPublicID, t],
  );

  const deliveryRows = useMemo<Array<[string, string]>>(
    () =>
      delivery
        ? [
            [t("webhooks.detail.attemptCount"), String(delivery.attempt_count)],
            [
              t("webhooks.detail.lastStatus"),
              delivery.last_status_code
                ? String(delivery.last_status_code)
                : "-",
            ],
            [
              t("webhooks.detail.nextAttempt"),
              formatDateTime(delivery.next_attempt_at),
            ],
            [
              t("webhooks.detail.lastAttempt"),
              formatDateTime(delivery.last_attempt_at),
            ],
            [
              t("webhooks.detail.succeededAt"),
              formatDateTime(delivery.succeeded_at),
            ],
            [
              t("webhooks.detail.createdAt"),
              formatDateTime(delivery.created_at),
            ],
          ]
        : [],
    [delivery, t],
  );

  async function load() {
    if (!accessToken) return;
    setLoading(true);
    try {
      const result = await getWebhookDelivery(accessToken, Number(deliveryId));
      setDelivery(result.webhook_delivery);
      setRetries(result.retries ?? []);
      setReplays(result.replays ?? []);
      setCanReplay(result.can_replay);
      setEventPublicID(result.event_public_id);
    } catch (err) {
      toast.error(
        err instanceof APIError ? err.message : t("webhooks.detail.loadFailed"),
      );
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void load();
  }, [accessToken, deliveryId]);

  return (
    <>
      <Header fixed>
        <Search className="me-auto" />
        <ThemeSwitch />
        <ConfigDrawer />
        <ProfileDropdown />
      </Header>

      <Main fixed className="flex min-w-0 flex-1 flex-col gap-4 sm:gap-6">
        <div className="flex min-w-0 max-w-full flex-col gap-5">
          <PageHeader
            title={t("webhooks.detailTitle")}
            badge={
              delivery ? (
                <Badge variant={webhookStatusVariant(delivery.status)}>
                  {t(`webhooks.status.${delivery.status}`)}
                </Badge>
              ) : null
            }
            description={t("webhooks.detail.description")}
            back={{ to: "/webhooks", label: t("common.back") }}
            className="sm:items-center"
            actions={
              <Button
                className="w-full sm:w-auto"
                variant="outline"
                onClick={() => setAction(canReplay ? "replay" : "retry")}
                disabled={
                  loading || (!canReplay && delivery?.status !== "failed")
                }
              >
                <RotateCcw data-icon="inline-start" />
                {t(canReplay ? "webhooks.replay" : "webhooks.retry")}
              </Button>
            }
          />

          {loading ? (
            <DetailSkeleton />
          ) : delivery ? (
            <div className="grid min-w-0 max-w-full gap-4 xl:grid-cols-[minmax(0,1fr)_420px]">
              <div className="flex min-w-0 flex-col gap-4">
                <DetailCard
                  title={t("webhooks.detail.overview")}
                  description={delivery.delivery_no}
                >
                  <DetailTable rows={overviewRows} />
                </DetailCard>

                <DetailCard
                  title={t("webhooks.detail.attempts")}
                  description={t("webhooks.detail.requestNote")}
                >
                  <DetailTable rows={deliveryRows} />
                </DetailCard>

                <DetailCard title={t("webhooks.detail.failure")}>
                  <div className="flex min-w-0 flex-col gap-3">
                    <ReadOnlyBlock
                      label={t("webhooks.detail.lastError")}
                      value={delivery.last_error || "-"}
                    />
                    <ReadOnlyBlock
                      label={t("webhooks.detail.lastResponseBody")}
                      value={delivery.last_response_body || "-"}
                      monospace
                    />
                  </div>
                </DetailCard>
                {replays.length > 0 && (
                  <DetailCard title={t("webhooks.detail.replayHistory")}>
                    <div className="flex flex-col gap-3">
                      {replays.map((item) => (
                        <div
                          key={item.id}
                          className="flex min-w-0 flex-col gap-2 rounded-md border p-3 text-sm"
                        >
                          <div className="flex items-start justify-between gap-3">
                            <span className="min-w-0 break-words">
                              {item.reason}
                            </span>
                            <Badge variant={webhookStatusVariant(item.status)}>
                              {t(`webhooks.replayStatus.${item.status}`)}
                            </Badge>
                          </div>
                          <DetailTable
                            rows={[
                              [
                                t("webhooks.detail.operationId"),
                                item.operation_id,
                              ],
                              [
                                t("webhooks.detail.operatorId"),
                                String(item.operator_id),
                              ],
                              [
                                t("webhooks.detail.createdAt"),
                                formatDateTime(item.created_at),
                              ],
                              [
                                t("webhooks.detail.lastStatus"),
                                item.last_status_code
                                  ? String(item.last_status_code)
                                  : "-",
                              ],
                              [
                                t("webhooks.detail.lastError"),
                                item.last_error || "-",
                              ],
                            ]}
                          />
                        </div>
                      ))}
                    </div>
                  </DetailCard>
                )}
              </div>

              <div className="flex min-w-0 flex-col gap-4">
                <DetailCard title={t("webhooks.detail.requestTitle")}>
                  <div className="flex min-w-0 flex-col gap-3">
                    <ReadOnlyBlock
                      label={t("webhooks.detail.deliveryNo")}
                      value={delivery.delivery_no}
                      monospace
                    />
                    <ReadOnlyBlock
                      label={t("webhooks.detail.eventType")}
                      value={formatWebhookEventType(delivery.event_type, t)}
                    />
                    <ReadOnlyBlock
                      label={t("webhooks.detail.targetUrl")}
                      value={delivery.target_url}
                      monospace
                    />
                  </div>
                </DetailCard>

                <DetailCard title={t("webhooks.detail.raw")}>
                  <div className="max-h-[56vh] overflow-auto rounded-md border bg-muted">
                    <pre className="min-w-max px-3 py-2 text-xs leading-6">
                      {JSON.stringify(delivery, null, 2)}
                    </pre>
                  </div>
                </DetailCard>
                <DetailCard title={t("webhooks.detail.retryHistory")}>
                  {retries.length === 0 ? (
                    <p className="text-sm text-muted-foreground">
                      {t("webhooks.detail.noRetryHistory")}
                    </p>
                  ) : (
                    <div className="flex flex-col gap-3">
                      {retries.map((item) => (
                        <div
                          key={item.id}
                          className="rounded-md border p-3 text-sm"
                        >
                          <div className="flex justify-between gap-3">
                            <span>{item.reason}</span>
                            <span className="text-xs text-muted-foreground">
                              {formatDateTime(item.created_at)}
                            </span>
                          </div>
                          <div className="mt-1 text-xs text-muted-foreground">
                            {t("webhooks.detail.operator", {
                              id: item.operator_id,
                            })}
                          </div>
                          <details className="mt-2">
                            <summary className="cursor-pointer text-xs font-medium">
                              {t("webhooks.detail.previousResult")}
                            </summary>
                            <pre className="mt-2 max-h-48 overflow-auto rounded-md bg-muted p-2 text-xs">
                              {JSON.stringify(item.previous_result, null, 2)}
                            </pre>
                          </details>
                        </div>
                      ))}
                    </div>
                  )}
                </DetailCard>
              </div>
            </div>
          ) : null}
        </div>
      </Main>

      {accessToken && delivery && action && (
        <RetryDeliveryDialog
          accessToken={accessToken}
          delivery={delivery}
          mode={action}
          onClose={() => setAction(null)}
          onRetried={() => void load()}
        />
      )}
    </>
  );
}
