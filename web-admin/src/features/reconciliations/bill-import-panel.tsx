import { format } from "date-fns";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { DatePicker } from "@/components/date-picker";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { useAuthStore } from "@/features/auth/store";
import { apiRequest } from "@/lib/api";

export function BillImportPanel() {
  const { t } = useTranslation();
  const token = useAuthStore((state) => state.accessToken);
  const [saving, setSaving] = useState(false);
  const [billDate, setBillDate] = useState<Date>();
  const [coverageFrom, setCoverageFrom] = useState<Date>();
  const [coverageTo, setCoverageTo] = useState<Date>();
  const [coverage, setCoverage] = useState("");
  const [result, setResult] = useState<{
    row_count: number;
    discrepancy_count: number;
  }>();

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!token || saving || !billDate) return;
    const fields = new FormData(event.currentTarget);
    const file = fields.get("bill");
    if (!(file instanceof File) || !file.size) return;
    const query = new URLSearchParams({
      channel_account_id: String(fields.get("account")),
      bill_date: format(billDate, "yyyy-MM-dd"),
    });
    setSaving(true);
    setResult(undefined);
    try {
      const response = await apiRequest<{
        bill_import: NonNullable<typeof result>;
      }>(`/v1/admin/reconciliation-bills/wechat?${query}`, {
        method: "POST",
        headers: { "Content-Type": "text/csv" },
        body: file,
        accessToken: token,
      });
      setResult(response.bill_import);
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : t("discrepancies.billFailed"),
      );
    } finally {
      setSaving(false);
    }
  }

  async function checkCoverage(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!token || !coverageFrom || !coverageTo) return;
    const fields = new FormData(event.currentTarget);
    const query = new URLSearchParams({
      channel_account_id: String(fields.get("account")),
      from: format(coverageFrom, "yyyy-MM-dd"),
      to: format(coverageTo, "yyyy-MM-dd"),
    });
    try {
      const { missing_dates } = await apiRequest<{ missing_dates: string[] }>(
        `/v1/admin/reconciliation-bills?${query}`,
        { accessToken: token },
      );
      setCoverage(
        missing_dates.length
          ? t("discrepancies.billMissing", { dates: missing_dates.join(", ") })
          : t("discrepancies.billComplete"),
      );
    } catch (error) {
      setCoverage("");
      toast.error(
        error instanceof Error ? error.message : t("discrepancies.loadFailed"),
      );
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("discrepancies.billImport")}</CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-6">
        <form
          onSubmit={(event) => void submit(event)}
          className="flex flex-col gap-4"
        >
          <FieldGroup className="grid gap-3 sm:grid-cols-3">
            <Field>
              <FieldLabel htmlFor="bill-account">
                {t("discrepancies.billAccount")}
              </FieldLabel>
              <Input
                id="bill-account"
                type="number"
                min="1"
                name="account"
                required
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="bill-date">
                {t("discrepancies.billDate")}
              </FieldLabel>
              <DatePicker id="bill-date" selected={billDate} onSelect={setBillDate} />
            </Field>
            <Field>
              <FieldLabel htmlFor="bill-file">
                {t("discrepancies.billFile")}
              </FieldLabel>
              <Input
                id="bill-file"
                type="file"
                name="bill"
                accept=".csv,text/csv"
                required
              />
            </Field>
          </FieldGroup>
          <div className="flex flex-wrap items-center gap-3">
            <Button disabled={saving || !billDate} type="submit" variant="outline">
              {t("discrepancies.importBill")}
            </Button>
            {result && (
              <p role="status" className="text-sm text-muted-foreground">
                {t("discrepancies.billResult", {
                  rows: result.row_count,
                  differences: result.discrepancy_count,
                })}
              </p>
            )}
          </div>
        </form>
        <form
          onSubmit={(event) => void checkCoverage(event)}
          className="flex flex-col gap-4"
        >
          <FieldGroup className="grid gap-3 sm:grid-cols-3">
            <Field>
              <FieldLabel htmlFor="coverage-account">
                {t("discrepancies.billAccount")}
              </FieldLabel>
              <Input
                id="coverage-account"
                name="account"
                type="number"
                min="1"
                required
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="coverage-from">
                {t("discrepancies.billFrom")}
              </FieldLabel>
              <DatePicker id="coverage-from" selected={coverageFrom} onSelect={setCoverageFrom} />
            </Field>
            <Field>
              <FieldLabel htmlFor="coverage-to">
                {t("discrepancies.billTo")}
              </FieldLabel>
              <DatePicker id="coverage-to" selected={coverageTo} onSelect={setCoverageTo} />
            </Field>
          </FieldGroup>
          <div className="flex flex-wrap items-center gap-3">
            <Button disabled={!coverageFrom || !coverageTo} type="submit" variant="outline">
              {t("discrepancies.billCoverage")}
            </Button>
            {coverage && (
              <p role="status" className="text-sm text-muted-foreground">
                {coverage}
              </p>
            )}
          </div>
        </form>
      </CardContent>
    </Card>
  );
}
