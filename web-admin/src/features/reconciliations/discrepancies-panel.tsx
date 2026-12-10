import { useCallback, useEffect, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { createDataTable } from "@/components/data-table";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useAuthStore } from "@/features/auth/store";
import { me } from "@/features/auth/api";
import { apiRequest } from "@/lib/api";
import { formatDateTime } from "@/lib/date";
import { formatMinorAmount } from "@/lib/money";
import { discrepancyRefundFields } from "./discrepancy-action";

type Discrepancy = {
  id: number;
  gateway_order_no: string;
  channel?: string;
  channel_trade_no?: string;
  local_order_status: string;
  provider_status: string;
  kind: string;
  status: string;
  source: string;
  observed_at: string;
  reported_amount?: number;
  reported_currency?: string;
  version: number;
  resolution_path?: string;
  claimed_by?: number;
  provider_snapshot?: Record<string, unknown>;
};

type Action = {
  id: number;
  action: string;
  reason: string;
  operator_id: number;
  created_at: string;
};
const Table = createDataTable<Discrepancy>();
const path = "/v1/admin/payment-discrepancies";

export function DiscrepanciesPanel({
  refreshVersion,
}: {
  refreshVersion: number;
}) {
  const { t } = useTranslation();
  const token = useAuthStore((state) => state.accessToken);
  const roles = useAuthStore((state) => state.user?.roles);
  const [loadedRoles, setLoadedRoles] = useState<string[]>([]);
  const [items, setItems] = useState<Discrepancy[]>([]);
  const [page, setPage] = useState(1);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [selected, setSelected] = useState<Discrepancy | null>(null);
  const [actions, setActions] = useState<Action[]>([]);
  const [webhookStatus, setWebhookStatus] = useState<string | undefined>();
  const [action, setAction] = useState("review");
  const [reason, setReason] = useState("");
  const [refundNo, setRefundNo] = useState("");
  const [channelRefundNo, setChannelRefundNo] = useState("");
  const [merchantConfirmed, setMerchantConfirmed] = useState(false);
  const [saving, setSaving] = useState(false);
  const [operationID, setOperationID] = useState("");

  const load = useCallback(async () => {
    if (!token) return;
    setLoading(true);
    try {
      const result = await apiRequest<{ items: Discrepancy[]; total: number }>(
        `${path}?page=${page}&page_size=20`,
        { accessToken: token },
      );
      setItems(result.items);
      setTotal(result.total);
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : t("discrepancies.loadFailed"),
      );
    } finally {
      setLoading(false);
    }
  }, [page, t, token]);

  useEffect(() => {
    void load();
  }, [load, refreshVersion]);
  useEffect(() => {
    if (!token || roles) return;
    let active = true;
    void me(token)
      .then(({ user }) => {
        if (active) setLoadedRoles(user.roles);
      })
      .catch(() => {
        if (active) setLoadedRoles([]);
      });
    return () => {
      active = false;
    };
  }, [token, roles]);

  async function open(id: number) {
    if (!token) return;
    try {
      const result = await apiRequest<{
        payment_discrepancy: Discrepancy;
        actions?: Action[];
        webhook_delivery?: { status: string };
      }>(`${path}/${id}`, { accessToken: token });
      setSelected(result.payment_discrepancy);
      setActions(result.actions ?? []);
      setWebhookStatus(result.webhook_delivery?.status);
      setAction(
        result.payment_discrepancy.resolution_path === "refund"
          ? "resolve_refund"
          : result.payment_discrepancy.resolution_path === "fulfillment"
            ? "resolve_fulfillment"
            : "review",
      );
      setReason("");
      setRefundNo("");
      setChannelRefundNo("");
      setMerchantConfirmed(false);
      setOperationID(crypto.randomUUID());
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : t("discrepancies.loadFailed"),
      );
    }
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!selected || !token || saving) return;
    setSaving(true);
    try {
      await apiRequest(`${path}/${selected.id}/actions`, {
        method: "POST",
        accessToken: token,
        body: JSON.stringify({
          operation_id: operationID,
          version: selected.version,
          action,
          reason,
          merchant_confirmation: merchantConfirmed,
          ...discrepancyRefundFields(action, {
            refund_no: refundNo,
            channel_refund_no: channelRefundNo,
            refund_amount: selected.reported_amount ?? 0,
            refund_currency: selected.reported_currency ?? "",
          }),
        }),
      });
      await Promise.all([open(selected.id), load()]);
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : t("discrepancies.saveFailed"),
      );
    } finally {
      setSaving(false);
    }
  }

  const canAct = Boolean(
    (roles ?? loadedRoles).includes("super_admin") &&
    selected &&
    selected.status !== "resolved",
  );
  const availableActions =
    selected?.resolution_path === "refund"
      ? ["resolve_refund"]
      : selected?.resolution_path === "fulfillment"
        ? ["resolve_fulfillment"]
        : selected?.kind === "closed_but_paid"
          ? ["review", "claim_refund", "resolve_refund", "confirm_fulfillment"]
          : ["review"];

  return (
    <Card className="min-w-0">
      <CardContent className="flex flex-col gap-4">
        <Table
          data={items}
          columns={[
            {
              accessorKey: "gateway_order_no",
              header: t("reconciliations.table.order"),
            },
            {
              accessorKey: "channel",
              header: t("reconciliations.table.channel"),
            },
            {
              accessorKey: "kind",
              header: t("discrepancies.kind"),
              cell: ({ row }) =>
                t(`discrepancies.kinds.${row.original.kind}`, {
                  defaultValue: row.original.kind,
                }),
            },
            {
              accessorKey: "status",
              header: t("reconciliations.table.status"),
              cell: ({ row }) => (
                <Badge variant="outline">
                  {t(`discrepancies.status.${row.original.status}`)}
                </Badge>
              ),
            },
            {
              accessorKey: "observed_at",
              header: t("discrepancies.observedAt"),
              cell: ({ row }) => formatDateTime(row.original.observed_at),
            },
            {
              id: "actions",
              cell: ({ row }) => (
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => void open(row.original.id)}
                >
                  {t("common.view")}
                </Button>
              ),
            },
          ]}
          pageSize={20}
          pagination={false}
          loading={loading}
          loadingText={t("common.loading")}
          emptyText={t("discrepancies.empty")}
        />
        {total > 20 && (
          <div className="flex items-center justify-end gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={loading || page <= 1}
              onClick={() => setPage(page - 1)}
            >
              {t("dataTable.previous")}
            </Button>
            <span className="text-sm tabular-nums">
              {page} / {Math.ceil(total / 20)}
            </span>
            <Button
              variant="outline"
              size="sm"
              disabled={loading || page * 20 >= total}
              onClick={() => setPage(page + 1)}
            >
              {t("dataTable.next")}
            </Button>
          </div>
        )}
      </CardContent>
      <Dialog
        open={selected !== null}
        onOpenChange={(open) => {
          if (!open && !saving) setSelected(null);
        }}
      >
        <DialogContent className="max-h-[85svh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{t("discrepancies.detail")}</DialogTitle>
            <DialogDescription>{selected?.gateway_order_no}</DialogDescription>
          </DialogHeader>
          {selected && (
            <>
              <dl className="grid grid-cols-2 gap-3 text-sm">
                <div>
                  <dt className="text-muted-foreground">
                    {t("discrepancies.tradeNo")}
                  </dt>
                  <dd className="break-all">
                    {selected.channel_trade_no || "—"}
                  </dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">
                    {t("reconciliations.table.providerStatus")}
                  </dt>
                  <dd>{selected.provider_status}</dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">
                    {t("discrepancies.localStatus")}
                  </dt>
                  <dd>{selected.local_order_status}</dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">
                    {t("home.labels.amount")}
                  </dt>
                  <dd>
                    {selected.reported_amount != null &&
                    selected.reported_currency
                      ? formatMinorAmount(
                          selected.reported_amount,
                          selected.reported_currency,
                        )
                      : "—"}
                  </dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">
                    {t("discrepancies.webhook")}
                  </dt>
                  <dd>
                    {webhookStatus
                      ? t(`webhooks.status.${webhookStatus}`, {
                          defaultValue: webhookStatus,
                        })
                      : "—"}
                  </dd>
                </div>
              </dl>
              <details className="text-sm">
                <summary>{t("discrepancies.evidence")}</summary>
                <pre className="overflow-auto whitespace-pre-wrap break-all text-xs">
                  {JSON.stringify(selected.provider_snapshot ?? {}, null, 2)}
                </pre>
              </details>
              {actions.length > 0 && (
                <ol className="flex flex-col gap-2 text-sm">
                  {actions.map((item) => (
                    <li key={item.id} className="rounded-md border p-2">
                      <span className="font-medium">
                        {t(`discrepancies.actions.${item.action}`)}
                      </span>
                      <p>{item.reason}</p>
                      <p className="text-muted-foreground">
                        #{item.operator_id} · {formatDateTime(item.created_at)}
                      </p>
                    </li>
                  ))}
                </ol>
              )}
              {canAct && (
                <form
                  onSubmit={(event) => void submit(event)}
                  className="flex flex-col gap-4"
                >
                  <FieldGroup>
                    <Field>
                      <FieldLabel htmlFor="discrepancy-action">
                        {t("discrepancies.action")}
                      </FieldLabel>
                      <Select value={action} onValueChange={setAction}>
                        <SelectTrigger id="discrepancy-action">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectGroup>
                            {availableActions.map((value) => (
                              <SelectItem key={value} value={value}>
                                {t(`discrepancies.actions.${value}`)}
                              </SelectItem>
                            ))}
                          </SelectGroup>
                        </SelectContent>
                      </Select>
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="discrepancy-reason">
                        {t("discrepancies.reason")}
                      </FieldLabel>
                      <Input
                        id="discrepancy-reason"
                        required
                        maxLength={500}
                        value={reason}
                        onChange={(event) => setReason(event.target.value)}
                      />
                    </Field>
                    {action === "resolve_refund" && (
                      <>
                        <Field>
                          <FieldLabel htmlFor="discrepancy-refund-no">
                            {t("refunds.fields.refundNo")}
                          </FieldLabel>
                          <Input
                            id="discrepancy-refund-no"
                            value={refundNo}
                            onChange={(event) =>
                              setRefundNo(event.target.value)
                            }
                          />
                        </Field>
                        <Field>
                          <FieldLabel htmlFor="discrepancy-channel-refund-no">
                            {t("refunds.fields.channelRefund")}
                          </FieldLabel>
                          <Input
                            id="discrepancy-channel-refund-no"
                            value={channelRefundNo}
                            onChange={(event) =>
                              setChannelRefundNo(event.target.value)
                            }
                          />
                        </Field>
                      </>
                    )}
                    {action !== "review" && (
                      <Field orientation="horizontal">
                        <Checkbox
                          id="discrepancy-confirmed"
                          checked={merchantConfirmed}
                          onCheckedChange={(value) =>
                            setMerchantConfirmed(value === true)
                          }
                        />
                        <FieldLabel htmlFor="discrepancy-confirmed">
                          {t(
                            action === "claim_refund"
                              ? "discrepancies.confirmNoFulfillment"
                              : "discrepancies.merchantConfirmation",
                          )}
                        </FieldLabel>
                      </Field>
                    )}
                  </FieldGroup>
                  <Button type="submit" disabled={saving || !reason.trim()}>
                    {t("discrepancies.submit")}
                  </Button>
                </form>
              )}
            </>
          )}
        </DialogContent>
      </Dialog>
    </Card>
  );
}
