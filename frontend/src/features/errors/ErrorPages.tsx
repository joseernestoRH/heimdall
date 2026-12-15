"use client";
import { Compass, TriangleAlert } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { EmptyState } from "@/components/states/States";
import { Button } from "@/components/ui/button";

export function NotFoundPage() {
  return (
    <EmptyState
      title="Page not found"
      icon={<Compass aria-hidden className="size-5" />}
      action={
        <Button asChild variant="outline" size="sm">
          <Link href="/">Back to overview</Link>
        </Button>
      }
    >
      The address does not match any console page.
    </EmptyState>
  );
}

export function RouteErrorPage() {
  const router = useRouter();
  return (
    <main className="grid min-h-dvh place-items-center p-6">
      <EmptyState
        title="Something went wrong"
        icon={<TriangleAlert aria-hidden className="size-5" />}
        action={
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              router.push("/");
              router.refresh();
            }}
          >
            Reload console
          </Button>
        }
      >
        The console hit an unexpected error while rendering this page. No data was changed.
      </EmptyState>
    </main>
  );
}
