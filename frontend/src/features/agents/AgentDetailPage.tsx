"use client";

import { ArrowLeft, KeyRound, Loader2, ShieldOff } from "lucide-react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useState } from "react";
import { asApiError } from "@/api/errors";
import { Panel } from "@/components/layout/Panel";
import { Freshness } from "@/components/states/Freshness";
import { useNotice } from "@/components/states/Notice";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { pathParam } from "@/lib/pathParam";
import { formatUtc } from "@/lib/format";
import { cn } from "@/lib/utils";
import { useOwnerPermissions } from "@/features/shared/permissions";
import { AGENT_STATUS_META } from "./agentStatus";
import { EnrollmentDialog } from "./EnrollmentDialog";
import { useRevokeAgent } from "./mutations";
import { useAgentQuery } from "./queries";

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 font-mono text-sm tabular">{value}</dd>
    </div>
  );
}

export default function AgentDetailPage() {
  const agentId = pathParam(useParams().agentId);
  const query = useAgentQuery(agentId);
  const { canManageAgents, loading: roleLoading } = useOwnerPermissions();
  const revoke = useRevokeAgent();
  const { notify } = useNotice();
  const [enrolling, setEnrolling] = useState(false);
  const [enrollmentSession, setEnrollmentSession] = useState(0);
  const [confirmRevoke, setConfirmRevoke] = useState(false);
  const [revokeError, setRevokeError] = useState<unknown>(null);

  const back = (
    <Link href="/agents" className="inline-flex items-center gap-1 text-sm text-muted-foreground hover:text-foreground">
      <ArrowLeft aria-hidden className="size-4" /> Agents
    </Link>
  );

  if (query.isPending) {
    return (
      <div className="space-y-4">
        {back}
        <PanelSkeleton rows={6} label="Loading agent" />
      </div>
    );
  }

  if (query.isError) {
    const notFound = asApiError(query.error).kind === "not_found";
    return (
      <div className="space-y-4">
        {back}
        {notFound ? (
          <EmptyState title="Agent not found">It does not exist, was removed, or belongs to another owner.</EmptyState>
        ) : (
          <ErrorState error={query.error} onRetry={() => void query.refetch()} />
        )}
      </div>
    );
  }

  const agent = query.data;
  const meta = AGENT_STATUS_META[agent.status];
  const revoked = agent.status === "revoked";

  async function onRevoke() {
    setRevokeError(null);
    try {
      const next = await revoke.mutateAsync(agent.id);
      setConfirmRevoke(false);
      notify(`Revoked ${next.name}.`);
    } catch (err) {
      setRevokeError(err);
    }
  }

  return (
    <div className="space-y-5">
      <div className="space-y-3">
        {back}
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 space-y-1.5">
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="truncate text-xl font-semibold tracking-tight">{agent.name}</h1>
              <span
                className={cn(
                  "inline-flex rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset",
                  meta.className,
                )}
              >
                {meta.label}
              </span>
            </div>
            <p className="font-mono text-xs break-all text-muted-foreground">{agent.id}</p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Freshness
              updatedAt={query.dataUpdatedAt}
              isFetching={query.isFetching}
              refreshFailed={query.isRefetchError}
            />
            {canManageAgents && !roleLoading && !revoked && (
              <>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    setEnrollmentSession((n) => n + 1);
                    setEnrolling(true);
                  }}
                >
                  <KeyRound aria-hidden /> Create enrollment
                </Button>
                <Button size="sm" variant="outline" className="text-unhealthy-fg" onClick={() => setConfirmRevoke(true)}>
                  <ShieldOff aria-hidden /> Revoke
                </Button>
              </>
            )}
          </div>
        </div>
      </div>

      <div className="grid gap-4 lg:grid-cols-2">
        <Panel title="Status" description="Server-observed liveness and certificate window.">
          <dl className="grid grid-cols-2 gap-4">
            <Stat label="Last heartbeat" value={agent.lastHeartbeatAt ? formatUtc(agent.lastHeartbeatAt) : "—"} />
            <Stat
              label="Certificate expires"
              value={agent.certificateExpiresAt ? formatUtc(agent.certificateExpiresAt) : "—"}
            />
          </dl>
        </Panel>
        <Panel title="Workload" description="Bounded concurrent checks and assigned private monitors.">
          <dl className="grid grid-cols-3 gap-4">
            <Stat label="Capacity" value={String(agent.capacity)} />
            <Stat label="Pending jobs" value={String(agent.pending)} />
            <Stat label="Assigned monitors" value={String(agent.assignedMonitors)} />
          </dl>
        </Panel>
      </div>

      {enrolling && (
        <EnrollmentDialog
          key={`enroll-${agent.id}-${enrollmentSession}`}
          agentId={agent.id}
          agentName={agent.name}
          open
          onOpenChange={(o) => !o && setEnrolling(false)}
        />
      )}

      <AlertDialog open={confirmRevoke} onOpenChange={(o) => !revoke.isPending && setConfirmRevoke(o)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Revoke {agent.name}?</AlertDialogTitle>
            <AlertDialogDescription>
              Revocation takes precedence over certificate renewal. The agent cannot receive new work, and private
              monitors bound to it will stop dispatching until rebound by an admin.
            </AlertDialogDescription>
          </AlertDialogHeader>
          {revokeError !== null && <ErrorState compact error={revokeError} />}
          <AlertDialogFooter>
            <AlertDialogCancel disabled={revoke.isPending}>Cancel</AlertDialogCancel>
            <Button variant="destructive" onClick={() => void onRevoke()} disabled={revoke.isPending}>
              {revoke.isPending && <Loader2 aria-hidden className="animate-spin" />}
              Revoke agent
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
