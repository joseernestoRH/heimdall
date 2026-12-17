"use client";

import { Check, Copy, Loader2 } from "lucide-react";
import { useEffect, useState } from "react";
import type { Enrollment } from "@/api/schemas";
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
import { formatUtc } from "@/lib/format";
import { useCreateEnrollment } from "./mutations";

interface EnrollmentDialogProps {
  agentId: string;
  agentName: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/**
 * Shows enrollment material once. Mount only while open (keyed by the parent)
 * so closing destroys the token. Never write it into React Query or logs.
 */
export function EnrollmentDialog({ agentId, agentName, open, onOpenChange }: EnrollmentDialogProps) {
  const enroll = useCreateEnrollment();
  const [enrollment, setEnrollment] = useState<Enrollment | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    let cancelled = false;
    void enroll
      .mutateAsync(agentId)
      .then((result) => {
        if (!cancelled) setEnrollment(result);
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(err);
      });
    return () => {
      cancelled = true;
    };
    // Mount-once fetch: parent remounts this dialog for each enrollment session.
    // eslint-disable-next-line react-hooks/exhaustive-deps -- intentional one-shot
  }, [agentId]);

  async function copyToken() {
    if (!enrollment) return;
    try {
      await navigator.clipboard.writeText(enrollment.token);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  const busy = enroll.isPending && !enrollment && error === null;

  return (
    <Dialog open={open} onOpenChange={(o) => !busy && onOpenChange(o)}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Enrollment token</DialogTitle>
          <DialogDescription>
            One-time token for {agentName}. Copy it now — Heimdall will not show it again, and it is not stored in the
            console cache.
          </DialogDescription>
        </DialogHeader>

        {busy && (
          <p className="flex items-center gap-2 text-sm text-muted-foreground">
            <Loader2 aria-hidden className="size-4 animate-spin" /> Creating enrollment…
          </p>
        )}
        {error !== null && <ErrorState compact error={error} />}
        {enrollment && (
          <div className="space-y-3">
            <div className="rounded-md border border-unknown/40 bg-unknown/8 p-3 text-sm">
              Treat this token as a secret. Do not paste it into tickets, logs, or screenshots.
            </div>
            <div className="space-y-1.5">
              <p className="text-xs font-medium text-muted-foreground">Token</p>
              <div className="flex items-start gap-2">
                <code
                  data-testid="enrollment-token"
                  className="min-w-0 flex-1 break-all rounded-md border bg-muted/40 px-3 py-2 font-mono text-xs"
                >
                  {enrollment.token}
                </code>
                <Button type="button" size="sm" variant="outline" onClick={() => void copyToken()}>
                  {copied ? <Check aria-hidden /> : <Copy aria-hidden />}
                  {copied ? "Copied" : "Copy"}
                </Button>
              </div>
            </div>
            <p className="text-xs text-muted-foreground">Expires {formatUtc(enrollment.expiresAt)}.</p>
          </div>
        )}

        <DialogFooter>
          <Button type="button" onClick={() => onOpenChange(false)} disabled={busy}>
            Done
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
