import { useEffect, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { listChannelAccounts } from "@/features/channels/api";
import type { ChannelAccount } from "@/features/channels/types";
import { APIError } from "@/lib/api";

import { updateOrder } from "./api";
import { orderChannelOptions } from "./channel-options";
import type { PaymentOrder } from "./types";

type OrderEditDialogProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  order: PaymentOrder | null;
  accessToken: string;
  onUpdated: (order: PaymentOrder) => void;
};

type EditForm = {
  business_type: string;
  subject: string;
  description: string;
  channel: string;
  pay_method: string;
};

const emptyForm: EditForm = {
  business_type: "",
  subject: "",
  description: "",
  channel: "",
  pay_method: "",
};

const noChannel = "__unset__";

export function OrderEditDialog({
  open,
  onOpenChange,
  order,
  accessToken,
  onUpdated,
}: OrderEditDialogProps) {
  const { t } = useTranslation();
  const [form, setForm] = useState<EditForm>(emptyForm);
  const [saving, setSaving] = useState(false);
  const [accounts, setAccounts] = useState<ChannelAccount[]>([]);
  const [channelLoadState, setChannelLoadState] = useState<
    "loading" | "ready" | "failed"
  >("loading");
  const channels = orderChannelOptions(accounts, order?.channel ?? "");
  const channelHint =
    channelLoadState === "loading"
      ? t("channels.loading")
      : channelLoadState === "failed"
        ? t("channels.loadFailed")
        : channels.length === 0
          ? t("channels.empty")
          : null;

  useEffect(() => {
    if (!open || !order) return;
    setForm({
      business_type: order.business_type ?? "",
      subject: order.subject ?? "",
      description: order.description ?? "",
      channel: order.channel ?? "",
      pay_method: order.pay_method ?? "",
    });
  }, [open, order]);

  useEffect(() => {
    if (!open || !accessToken) return;

    let active = true;
    setAccounts([]);
    setChannelLoadState("loading");
    void listChannelAccounts(accessToken)
      .then(({ items }) => {
        if (!active) return;
        setAccounts(items);
        setChannelLoadState("ready");
      })
      .catch(() => {
        if (active) setChannelLoadState("failed");
      });

    return () => {
      active = false;
    };
  }, [open, accessToken]);

  function setValue<K extends keyof EditForm>(key: K, value: EditForm[K]) {
    setForm((current) => ({ ...current, [key]: value }));
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!order || !accessToken) return;
    setSaving(true);
    try {
      const result = await updateOrder(accessToken, order.id, {
        business_type: form.business_type.trim() || undefined,
        subject: form.subject.trim(),
        description: form.description.trim() || undefined,
        channel: form.channel.trim() || undefined,
        pay_method: form.pay_method.trim() || undefined,
      });
      onUpdated(result.order);
      toast.success(t("common.feedback.updated"));
      onOpenChange(false);
    } catch (err) {
      toast.error(err instanceof APIError ? err.message : t("orders.edit.failed"));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t("orders.edit.title")}</DialogTitle>
          <DialogDescription>{t("orders.edit.description")}</DialogDescription>
        </DialogHeader>
        <form className="flex flex-col gap-4" onSubmit={handleSubmit}>
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="order_subject">
                {t("orders.edit.subject")}
              </FieldLabel>
              <Input
                id="order_subject"
                value={form.subject}
                required
                onChange={(event) => setValue("subject", event.target.value)}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="order_business_type">
                {t("orders.edit.businessType")}
              </FieldLabel>
              <Input
                id="order_business_type"
                value={form.business_type}
                onChange={(event) =>
                  setValue("business_type", event.target.value)
                }
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="order_description">
                {t("orders.edit.orderDescription")}
              </FieldLabel>
              <Textarea
                id="order_description"
                value={form.description}
                onChange={(event) =>
                  setValue("description", event.target.value)
                }
              />
            </Field>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="order_channel">
                  {t("orders.edit.channel")}
                </FieldLabel>
                <Select
                  value={form.channel || noChannel}
                  onValueChange={(value) =>
                    setValue("channel", value === noChannel ? "" : value)
                  }
                  disabled={saving || channelLoadState === "loading"}
                >
                  <SelectTrigger
                    id="order_channel"
                    className="w-full"
                    aria-describedby={channelHint ? "order_channel_hint" : undefined}
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      <SelectItem value={noChannel}>
                        {t("orders.edit.noChannel")}
                      </SelectItem>
                      {channels.map((channel) => (
                        <SelectItem key={channel} value={channel}>
                          {t(`channels.${channel}`, { defaultValue: channel })}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
                {channelHint && (
                  <FieldDescription id="order_channel_hint" role="status">
                    {channelHint}
                  </FieldDescription>
                )}
              </Field>
              <Field>
                <FieldLabel htmlFor="order_pay_method">
                  {t("orders.edit.payMethod")}
                </FieldLabel>
                <Input
                  id="order_pay_method"
                  value={form.pay_method}
                  onChange={(event) =>
                    setValue("pay_method", event.target.value)
                  }
                />
              </Field>
            </div>
          </FieldGroup>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              {t("orders.cancel")}
            </Button>
            <Button type="submit" disabled={saving}>
              {saving ? t("orders.edit.saving") : t("orders.edit.save")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
