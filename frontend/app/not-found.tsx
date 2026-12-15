import { NotFoundPage } from "@/features/errors/ErrorPages";

export const dynamic = "force-dynamic";

/** Minimal not-found: avoid nesting another AppShell when the console layout already wraps most routes. */
export default function NotFound() {
  return (
    <div className="mx-auto max-w-lg p-8">
      <NotFoundPage />
    </div>
  );
}
