"use client";
import { Moon, Sun, UserRound } from "lucide-react";
import { useState, type FormEvent } from "react";
import { PageHeader, Panel } from "@/components/layout/Panel";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ownerIdSchema, useIdentity } from "@/identity/identity";
import { POLL_INTERVAL_MS } from "@/lib/query";
import { useTheme } from "@/theme/theme";
import { SecretsPanel } from "./SecretsPanel";

function IdentityForm() {
  const { ownerId, switchOwner, switching } = useIdentity();
  const [value, setValue] = useState(ownerId);
  const [error, setError] = useState<string | null>(null);

  function submit(e: FormEvent) {
    e.preventDefault();
    if (switching) return;
    const parsed = ownerIdSchema.safeParse(value);
    if (!parsed.success) {
      setError(parsed.error.issues[0]?.message ?? "Invalid identity.");
      return;
    }
    setError(null);
    void switchOwner(parsed.data).catch((err: unknown) => {
      setError(err instanceof Error ? err.message : "Could not switch identity.");
    });
  }

  return (
    <form onSubmit={submit} className="space-y-3" noValidate>
      <div className="space-y-1.5">
        <Label htmlFor="owner-id">Owner ID</Label>
        <div className="flex flex-wrap gap-2">
          <Input
            id="owner-id"
            value={value}
            onChange={(e) => setValue(e.target.value)}
            className="max-w-xs font-mono"
            autoComplete="off"
            spellCheck={false}
            disabled={switching}
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? "owner-id-error owner-id-help" : "owner-id-help"}
          />
          <Button type="submit" variant="secondary" disabled={switching} aria-busy={switching || undefined}>
            {switching ? "Switching…" : "Switch identity"}
          </Button>
        </div>
        {error && (
          <p id="owner-id-error" className="text-sm text-unhealthy-fg">
            {error}
          </p>
        )}
        <p id="owner-id-help" className="text-xs text-muted-foreground">
          Active: <span className="font-mono">{ownerId}</span>. Switching clears every cached response so data from one
          owner is never shown to another.
        </p>
      </div>
    </form>
  );
}

function OidcOwnerForm() {
  const { ownerId, owners, switchOwner, switching, email, subject } = useIdentity();
  const [error, setError] = useState<string | null>(null);
  const who = email ?? subject;
  return (
    <div className="space-y-3">
      {who ? (
        <p className="text-sm text-muted-foreground">
          Signed in as <span className="font-medium text-foreground">{who}</span>
        </p>
      ) : null}
      <div className="space-y-1.5">
        <Label id="owner-switch-label">Owner</Label>
        <div role="radiogroup" aria-labelledby="owner-switch-label" className="flex flex-wrap gap-2">
          {owners.map((id) => (
            <Button
              key={id}
              type="button"
              role="radio"
              aria-checked={id === ownerId}
              variant={id === ownerId ? "default" : "outline"}
              disabled={switching || id === ownerId}
              onClick={() => {
                setError(null);
                void switchOwner(id).catch((err: unknown) => {
                  setError(err instanceof Error ? err.message : "Could not switch owner.");
                });
              }}
            >
              {id}
            </Button>
          ))}
        </div>
        {error ? <p className="text-sm text-unhealthy-fg">{error}</p> : null}
        <p className="text-xs text-muted-foreground">
          Active: <span className="font-mono">{ownerId}</span>. The API still checks that this account belongs to the
          selected owner.
        </p>
      </div>
      <a href="/api/auth/logout" className="text-sm font-medium text-primary underline-offset-4 hover:underline">
        Sign out
      </a>
    </div>
  );
}

export default function SettingsPage() {
  const { theme, setTheme } = useTheme();
  const { mode } = useIdentity();
  return (
    <div className="space-y-5">
      <PageHeader title="Settings" description="Console preferences for this browser. Nothing here changes monitors." />
      <div className="grid gap-4 xl:grid-cols-2">
        <Panel
          title={
            <span className="inline-flex items-center gap-2">
              <UserRound aria-hidden className="size-4" /> {mode === "oidc" ? "Owner" : "Development identity"}
            </span>
          }
          description={
            mode === "oidc"
              ? "Choose an owner for this session. Membership is enforced by the API."
              : "Local development only. The backend accepts it solely with HEIMDALL_DEV_OWNER_AUTH on a loopback address."
          }
        >
          {mode === "oidc" ? <OidcOwnerForm /> : <IdentityForm />}
        </Panel>
        <Panel title="Appearance" description="Stored in this browser.">
          <div role="radiogroup" aria-label="Theme" className="flex gap-2">
            {(
              [
                ["dark", "Dark", Moon],
                ["light", "Light", Sun],
              ] as const
            ).map(([value, label, Icon]) => (
              <Button
                key={value}
                role="radio"
                aria-checked={theme === value}
                variant={theme === value ? "default" : "outline"}
                onClick={() => setTheme(value)}
              >
                <Icon aria-hidden /> {label}
              </Button>
            ))}
          </div>
        </Panel>
        <SecretsPanel />
        <Panel title="Data and scope" description="How the console reads monitoring data." className="xl:col-span-2">
          <ul className="list-disc space-y-1.5 pl-5 text-sm text-muted-foreground">
            <li>All statistics come from the Heimdall API for the active owner. The console never fills in missing data.</li>
            <li>
              Data refreshes every {POLL_INTERVAL_MS / 1000}s while this tab is visible and pauses when it is hidden.
            </li>
            <li>All times are shown in UTC.</li>
            <li>
              Notification destinations are configured on the server and are not shown or editable here.
              {mode === "oidc"
                ? " Owner membership is enforced by the API."
                : " Production sign-in is not available in this development stub."}
            </li>
          </ul>
        </Panel>
      </div>
    </div>
  );
}
