import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { createDataTable, type DataTableColumn } from "@/components/data-table";
import { Pagination, PaginationContent, PaginationItem, PaginationNext, PaginationPrevious } from "@/components/ui/pagination";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useAuthStore } from "@/features/auth/store";
import { APIError, apiRequest } from "@/lib/api";
import { formatDateTime } from "@/lib/date";

type CloseCheck = {
  id: number;
  payment_order_id: number;
  gateway_order_no: string;
  channel?: string | null;
  channel_account_id?: number | null;
  close_source: string;
  status: string;
  attempt_count: number;
  next_attempt_at?: string | null;
  last_attempt_at?: string | null;
  last_provider_status?: string;
  last_error?: string;
  updated_at: string;
};

const Table = createDataTable<CloseCheck>();
const PAGE_SIZE = 20;

export function CloseChecksPanel() {
  const { t } = useTranslation();
  const token = useAuthStore((state) => state.accessToken);
  const [items, setItems] = useState<CloseCheck[]>([]);
  const [page, setPage] = useState(1);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [filters, setFilters] = useState({ status: "all", channel: "all", gateway_order_no: "" });
  const [applied, setApplied] = useState(filters);

  const load = useCallback(async () => {
    if (!token) return;
    setLoading(true);
    try {
      const query = new URLSearchParams({ page: String(page), page_size: String(PAGE_SIZE) });
      if (applied.status !== "all") query.set("status", applied.status);
      if (applied.channel !== "all") query.set("channel", applied.channel);
      if (applied.gateway_order_no) query.set("gateway_order_no", applied.gateway_order_no);
      const result = await apiRequest<{ items: CloseCheck[]; total: number }>(
        `/v1/admin/payment-close-checks?${query.toString()}`,
        { accessToken: token },
      );
      setItems(result.items);
      setTotal(result.total);
    } catch (error) {
      toast.error(error instanceof APIError ? error.message : t("reconciliations.closeChecks.loadFailed"));
    } finally {
      setLoading(false);
    }
  }, [applied, page, t, token]);

  useEffect(() => { void load(); }, [load]);

  const columns = useMemo<DataTableColumn<CloseCheck>[]>(() => [
    { accessorKey: "gateway_order_no", header: t("reconciliations.closeChecks.table.order") },
    { accessorKey: "channel", header: t("reconciliations.closeChecks.table.channel"), cell: ({ row }) => row.original.channel || "-" },
    { accessorKey: "close_source", header: t("reconciliations.closeChecks.table.source"), cell: ({ row }) => t(`reconciliations.closeChecks.sources.${row.original.close_source}`, { defaultValue: row.original.close_source }) },
    { accessorKey: "status", header: t("reconciliations.closeChecks.table.status"), cell: ({ row }) => <Badge variant={row.original.status === "manual_required" ? "destructive" : "outline"}>{t(`reconciliations.status.${row.original.status}`, { defaultValue: row.original.status })}</Badge> },
    { accessorKey: "attempt_count", header: t("reconciliations.closeChecks.table.attempts") },
    { accessorKey: "last_provider_status", header: t("reconciliations.closeChecks.table.lastResult"), cell: ({ row }) => <span title={row.original.last_error}>{row.original.last_provider_status || row.original.last_error || "-"}</span> },
    { accessorKey: "updated_at", header: t("reconciliations.closeChecks.table.updatedAt"), cell: ({ row }) => formatDateTime(row.original.updated_at) },
  ], [t]);

  function submit(event: FormEvent) {
    event.preventDefault();
    setPage(1);
    setApplied(filters);
  }

  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE));
  return <Card>
    <CardHeader><CardTitle>{t("reconciliations.closeChecks.title")}</CardTitle></CardHeader>
    <CardContent className="flex flex-col gap-4">
      <form className="flex flex-col gap-4" onSubmit={submit}>
        <FieldGroup className="grid md:grid-cols-4">
          <Field><FieldLabel id="close-check-status-label">{t("reconciliations.closeChecks.fields.status")}</FieldLabel><Select value={filters.status} onValueChange={(status) => setFilters((v) => ({ ...v, status }))}><SelectTrigger aria-labelledby="close-check-status-label" className="w-full"><SelectValue /></SelectTrigger><SelectContent><SelectGroup>{["all", "pending", "processing", "resolved", "manual_required"].map((value) => <SelectItem key={value} value={value}>{value === "all" ? t("common.all") : t(`reconciliations.status.${value}`, { defaultValue: value })}</SelectItem>)}</SelectGroup></SelectContent></Select></Field>
          <Field><FieldLabel id="close-check-channel-label">{t("reconciliations.closeChecks.fields.channel")}</FieldLabel><Select value={filters.channel} onValueChange={(channel) => setFilters((v) => ({ ...v, channel }))}><SelectTrigger aria-labelledby="close-check-channel-label" className="w-full"><SelectValue /></SelectTrigger><SelectContent><SelectGroup>{["all", "alipay", "wechat", "paypal"].map((value) => <SelectItem key={value} value={value}>{value === "all" ? t("common.all") : value}</SelectItem>)}</SelectGroup></SelectContent></Select></Field>
          <Field><FieldLabel id="close-check-order-label">{t("reconciliations.closeChecks.fields.order")}</FieldLabel><Input aria-labelledby="close-check-order-label" value={filters.gateway_order_no} onChange={(event) => setFilters((v) => ({ ...v, gateway_order_no: event.target.value }))} /></Field>
        </FieldGroup>
        <div><Button type="submit">{t("common.search")}</Button></div>
      </form>
      <Table data={items} columns={columns} loading={loading} pageSize={PAGE_SIZE} pagination={false} viewOptions />
      {pageCount > 1 && <Pagination className="justify-end"><PaginationContent><PaginationItem><PaginationPrevious href={page > 1 ? "#" : undefined} onClick={(event) => { event.preventDefault(); if (page > 1) setPage(page - 1); }} aria-disabled={page <= 1} tabIndex={page <= 1 ? -1 : undefined} className={page <= 1 ? "pointer-events-none opacity-50" : undefined} /></PaginationItem><PaginationItem><span aria-live="polite" className="px-3 text-sm text-muted-foreground">{page} / {pageCount}</span></PaginationItem><PaginationItem><PaginationNext href={page < pageCount ? "#" : undefined} onClick={(event) => { event.preventDefault(); if (page < pageCount) setPage(page + 1); }} aria-disabled={page >= pageCount} tabIndex={page >= pageCount ? -1 : undefined} className={page >= pageCount ? "pointer-events-none opacity-50" : undefined} /></PaginationItem></PaginationContent></Pagination>}
    </CardContent>
  </Card>;
}
