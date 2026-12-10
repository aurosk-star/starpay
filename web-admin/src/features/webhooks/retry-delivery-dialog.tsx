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

import { replayWebhookDelivery, retryWebhookDelivery } from "./api";
import type { WebhookDelivery } from "./types";

export function RetryDeliveryDialog({
  delivery,
  accessToken,
  onClose,
  onRetried,
  mode = "retry",
}: {
  delivery: WebhookDelivery;
  accessToken: string;
  onClose: () => void;
  onRetried: () => void;
  mode?: "retry" | "replay";
}) {
  const { t } = useTranslation();
  const reasonID = useId();
  const [reason, setReason] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [operationID, setOperationID] = useState("");
  const isReplay = mode === "replay";
  const title = t(isReplay ? "webhooks.replay" : "webhooks.retry");

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (submitting || !reason.trim()) return;
    setSubmitting(true);
    try {
      if (isReplay) {
        const id =
          operationID ||
          Array.from(crypto.getRandomValues(new Uint32Array(4)), (value) =>
            value.toString(16).padStart(8, "0"),
          ).join("");
        if (operationID === "") setOperationID(id);
        const { replay } = await replayWebhookDelivery(
          accessToken,
          delivery.id,
          id,
          reason,
        );
        if (replay.status === "failed") {
          toast.error(t("webhooks.replayFailed"));
        } else if (replay.status === "succeeded") {
          toast.success(t("webhooks.replaySucceeded"));
        } else {
          toast.info(t("webhooks.replayPending"));
        }
      } else {
        await retryWebhookDelivery(accessToken, delivery.id, reason);
        toast.success(t("common.feedback.retried"));
      }
      onRetried();
      onClose();
    } catch (err) {
      toast.error(
        err instanceof APIError
          ? err.message
          : t(isReplay ? "webhooks.replayPending" : "webhooks.retryFailed"),
      );
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !submitting && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>
            {t(
              isReplay
                ? "webhooks.replayReasonDescription"
                : "webhooks.retryReasonDescription",
            )}
          </DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => void submit(event)}
        >
          <FieldGroup>
            <Field data-disabled={submitting}>
              <FieldLabel htmlFor={reasonID}>
                {t("webhooks.retryReasonPlaceholder")}
              </FieldLabel>
              <Textarea
                id={reasonID}
                required
                maxLength={1000}
                disabled={submitting}
                readOnly={isReplay && operationID !== ""}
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
              {t("common.cancel")}
            </Button>
            <Button type="submit" disabled={!reason.trim() || submitting}>
              {title}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
