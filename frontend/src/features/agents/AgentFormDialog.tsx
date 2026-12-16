"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { Loader2 } from "lucide-react";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { asApiError } from "@/api/errors";
import type { Agent } from "@/api/schemas";
import { ErrorState } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useCreateAgent } from "./mutations";

const schema = z.object({
  name: z.string().trim().min(1, "Name is required.").max(120, "Name must be at most 120 characters."),
});

type FormValues = z.infer<typeof schema>;

interface AgentFormDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSaved: (agent: Agent) => void;
}

export function AgentFormDialog({ open, onOpenChange, onSaved }: AgentFormDialogProps) {
  const create = useCreateAgent();
  const [submitError, setSubmitError] = useState<unknown>(null);
  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: { name: "" },
    mode: "onTouched",
  });
  const { register, handleSubmit, formState } = form;

  async function onSubmit(values: FormValues) {
    setSubmitError(null);
    try {
      const agent = await create.mutateAsync(values.name.trim());
      onSaved(agent);
    } catch (err) {
      const e = asApiError(err);
      if (e.kind === "validation") {
        for (const field of e.fields) {
          if (field.field === "name") form.setError("name", { type: "server", message: field.message });
        }
        if (e.fields.length === 0) setSubmitError(err);
        return;
      }
      setSubmitError(err);
    }
  }

  const busy = create.isPending;

  return (
    <Dialog open={open} onOpenChange={(o) => !busy && onOpenChange(o)}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>New agent</DialogTitle>
          <DialogDescription>
            Registers a private monitoring agent for this owner. Enrollment happens after creation and shows a one-time token.
          </DialogDescription>
        </DialogHeader>
        <form id="agent-form" noValidate className="space-y-4" onSubmit={handleSubmit(onSubmit)}>
          <div className="space-y-1.5">
            <Label htmlFor="agent-name">Name</Label>
            <Input
              id="agent-name"
              autoComplete="off"
              aria-invalid={formState.errors.name ? true : undefined}
              disabled={busy}
              {...register("name")}
            />
            {formState.errors.name && (
              <p className="text-xs text-unhealthy-fg">{formState.errors.name.message}</p>
            )}
          </div>
          {submitError !== null && <ErrorState compact error={submitError} />}
        </form>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
            Cancel
          </Button>
          <Button type="submit" form="agent-form" disabled={busy}>
            {busy && <Loader2 aria-hidden className="animate-spin" />}
            Create agent
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
