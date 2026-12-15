"use client";
import { ShieldAlert } from "lucide-react";
import { HeimdallMark } from "@/components/layout/HeimdallMark";

export function ProductionBlocked() {
  return (
    <main className="grid min-h-dvh place-items-center bg-background p-6">
      <section
        aria-labelledby="blocked-title"
        className="w-full max-w-lg rounded-xl border bg-card p-8 text-card-foreground shadow-sm"
      >
        <div className="mb-6 flex items-center gap-3">
          <HeimdallMark className="size-8" />
          <span className="text-lg font-semibold tracking-tight">Heimdall</span>
        </div>
        <div className="flex items-start gap-3">
          <ShieldAlert aria-hidden className="mt-0.5 size-5 shrink-0 text-unknown-fg" />
          <div className="space-y-2">
            <h1 id="blocked-title" className="text-base font-semibold">
              Console unavailable in this build
            </h1>
            <p className="text-sm text-muted-foreground">
              Production authentication is not implemented yet. This build does not send any identity to the API and
              must not be exposed until authentication and authorization are in place.
            </p>
            <p className="text-sm text-muted-foreground">
              For local development, run the console with the development server against a loopback backend.
            </p>
          </div>
        </div>
      </section>
    </main>
  );
}
