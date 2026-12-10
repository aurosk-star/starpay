import { apiRequest } from "@/lib/api";

export type MonitorStatus = "ok" | "degraded";

export type ComponentStatus = {
  status: MonitorStatus;
  latency_ms: number;
  latency_us?: number;
  error?: string;
  checked_at: string;
  metadata?: Record<string, unknown>;
};

export type QueueStatus = {
  name: string;
  stream: string;
  group: string;
  status: MonitorStatus;
  length: number;
  pending: number;
  consumers: number;
  error?: string;
  checked_at: string;
};

export type RuntimeStatus = {
  status: MonitorStatus;
  go_version: string;
  goos: string;
  goarch: string;
  goroutines: number;
  alloc_bytes: number;
  checked_at: string;
};

export type MonitoringOverview = {
  database: ComponentStatus;
  redis: ComponentStatus;
  queues: QueueStatus[];
  runtime: RuntimeStatus;
  recovery?: {
    accounts: {
      channel_account_id: number | null;
      open_discrepancies: number;
      overdue_discrepancies: number;
      manual_close_checks: number;
    }[];
    failed_webhooks: number;
    expired_webhook_leases: number;
    oldest_pending_webhook_at?: string | null;
    error?: string;
  };
};

export function getMonitoringOverview(accessToken: string) {
  return apiRequest<{ monitoring: MonitoringOverview }>(
    "/v1/admin/monitoring/overview",
    {
      accessToken,
    },
  );
}
