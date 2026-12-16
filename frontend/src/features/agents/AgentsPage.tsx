"use client";

import { ChevronLeft, ChevronRight, Plus } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import type { Agent } from "@/api/schemas";
import { PageHeader, Panel } from "@/components/layout/Panel";
import { Freshness } from "@/components/states/Freshness";
import { useNotice } from "@/components/states/Notice";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { useIdentity } from "@/identity/identity";
import { formatUtc } from "@/lib/format";
import { useCursorStack } from "@/lib/useCursorStack";
import { cn } from "@/lib/utils";
import { useOwnerPermissions } from "@/features/shared/permissions";
import { AGENT_STATUS_META } from "./agentStatus";
import { AgentFormDialog } from "./AgentFormDialog";
import { useAgentsQuery } from "./queries";

function StatusPill({ status }: { status: Agent["status"] }) {
  const meta = AGENT_STATUS_META[status];
  return (
    <span className={cn("inline-flex rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset", meta.className)}>
      {meta.label}
    </span>
  );
}

export default function AgentsPage() {
  const { ownerId } = useIdentity();
  const { canManageAgents, loading: roleLoading } = useOwnerPermissions();
  const { notify } = useNotice();
  const router = useRouter();
  const { cursors, cursor, goPrev, goNext, canGoNext } = useCursorStack(`agents:${ownerId}`);
  const query = useAgentsQuery(cursor);
  const [creating, setCreating] = useState(false);

  const data = query.data;

  return (
    <div className="space-y-5">
      <PageHeader
        title="Agents"
        description="Private monitoring agents owned by the current identity. Destinations stay local to each agent."
        actions={
          <>
            {data && (
              <Freshness
                updatedAt={query.dataUpdatedAt}
                isFetching={query.isFetching}
                refreshFailed={query.isRefetchError}
              />
            )}
            {canManageAgents && !roleLoading && (
              <Button onClick={() => setCreating(true)}>
                <Plus aria-hidden /> New agent
              </Button>
            )}
          </>
        }
      />

      <Panel bodyClassName="p-0">
        {query.isPending ? (
          <PanelSkeleton rows={5} className="p-4" label="Loading agents" />
        ) : query.isError && !data ? (
          <div className="p-4">
            <ErrorState error={query.error} onRetry={() => void query.refetch()} />
          </div>
        ) : data && data.items.length === 0 ? (
          <EmptyState
            title="No agents yet"
            action={
              canManageAgents ? (
                <Button onClick={() => setCreating(true)}>
                  <Plus aria-hidden /> Register an agent
                </Button>
              ) : undefined
            }
          >
            Private monitors bind to an enrolled agent and a local alias. Public HTTP monitors do not need an agent.
          </EmptyState>
        ) : (
          data && (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[720px] text-sm">
                <caption className="sr-only">Private monitoring agents for this owner</caption>
                <thead>
                  <tr className="border-b text-left text-xs text-muted-foreground">
                    <th scope="col" className="py-2 pr-3 pl-4 font-medium">Status</th>
                    <th scope="col" className="px-3 py-2 font-medium">Agent</th>
                    <th scope="col" className="px-3 py-2 font-medium">Capacity</th>
                    <th scope="col" className="px-3 py-2 font-medium">Pending</th>
                    <th scope="col" className="px-3 py-2 font-medium">Monitors</th>
                    <th scope="col" className="py-2 pr-4 pl-3 font-medium">Last heartbeat</th>
                  </tr>
                </thead>
                <tbody>
                  {data.items.map((agent) => (
                    <tr key={agent.id} className="border-b last:border-0 hover:bg-accent/50">
                      <td className="py-2.5 pr-3 pl-4">
                        <StatusPill status={agent.status} />
                      </td>
                      <td className="max-w-72 px-3 py-2.5">
                        <Link
                          href={`/agents/${encodeURIComponent(agent.id)}`}
                          className="block truncate font-medium hover:underline"
                        >
                          {agent.name}
                        </Link>
                        <p className="mt-0.5 truncate font-mono text-xs text-muted-foreground">{agent.id}</p>
                      </td>
                      <td className="px-3 py-2.5 font-mono tabular">{agent.capacity}</td>
                      <td className="px-3 py-2.5 font-mono tabular">{agent.pending}</td>
                      <td className="px-3 py-2.5 font-mono tabular">{agent.assignedMonitors}</td>
                      <td className="py-2.5 pr-4 pl-3 font-mono text-xs tabular text-muted-foreground">
                        {agent.lastHeartbeatAt ? formatUtc(agent.lastHeartbeatAt) : "—"}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )
        )}

        {data && (data.nextCursor || cursors.length > 1) && (
          <div className="flex items-center justify-between gap-2 border-t px-4 py-2 text-xs text-muted-foreground">
            <span>Page {cursors.length}</span>
            <div className="flex gap-2">
              <Button size="sm" variant="outline" disabled={cursors.length === 1} onClick={goPrev}>
                <ChevronLeft aria-hidden /> Previous
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={!data.nextCursor || !canGoNext(data.nextCursor)}
                onClick={() => goNext(data.nextCursor)}
              >
                Next <ChevronRight aria-hidden />
              </Button>
            </div>
          </div>
        )}
      </Panel>

      {query.isRefetchError && data && <ErrorState compact error={query.error} onRetry={() => void query.refetch()} />}

      {creating && (
        <AgentFormDialog
          open
          onOpenChange={(o) => !o && setCreating(false)}
          onSaved={(agent) => {
            setCreating(false);
            notify(`Created ${agent.name}.`);
            router.push(`/agents/${encodeURIComponent(agent.id)}`);
          }}
        />
      )}
    </div>
  );
}
