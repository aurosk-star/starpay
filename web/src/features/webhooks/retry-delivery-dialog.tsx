import { useId, useState, type FormEvent } from "react";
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
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Textarea } from "@/components/ui/textarea";
import { APIError } from "@/lib/api";

import { retryWebhookDelivery } from "./api";

export function RetryDeliveryDialog({
  deliveryID,
  accessToken,
  onClose,
  onRetried,
}: {
  deliveryID: number;
  accessToken: string;
  onClose: () => void;
  onRetried: () => void;
}) {
  const { t } = useTranslation();
  const reasonID = useId();
  const [reason, setReason] = useState("");
  const [submitting, setSubmitting] = useState(false);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (submitting || !reason.trim()) return;
    setSubmitting(true);
    try {
      await retryWebhookDelivery(accessToken, deliveryID, reason);
      onRetried();
      onClose();
    } catch (err) {
      toast.error(
        err instanceof APIError ? err.message : t("webhooks.retryFailed"),
      );
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !submitting && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("webhooks.retry")}</DialogTitle>
          <DialogDescription>
            {t("webhooks.retryReasonDescription")}
          </DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => void submit(event)}
        >
          <FieldGroup>
            <Field data-disabled={submitting}>
              <FieldLabel htmlFor={reasonID}>
                {t("webhooks.retryReason")}
              </FieldLabel>
              <Textarea
                id={reasonID}
                required
                maxLength={1000}
                disabled={submitting}
                value={reason}
                onChange={(event) => setReason(event.target.value)}
              />
            </Field>
          </FieldGroup>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={submitting}
              onClick={onClose}
            >
              {t("webhooks.retryCancel")}
            </Button>
            <Button type="submit" disabled={!reason.trim() || submitting}>
              {t("webhooks.retry")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
