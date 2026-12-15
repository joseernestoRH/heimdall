"use client";
import { CircleCheck, Info, X } from "lucide-react";
import { createContext, use, useCallback, useMemo, useState, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

interface NoticeItem {
  id: number;
  tone: "success" | "info";
  text: string;
}

interface NoticeValue {
  notify: (text: string, tone?: NoticeItem["tone"]) => void;
}

const NoticeContext = createContext<NoticeValue | null>(null);
const NoticeListContext = createContext<{ items: NoticeItem[]; dismiss: (id: number) => void }>({
  items: [],
  dismiss: () => undefined,
});

let nextId = 1;

export function NoticeProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<NoticeItem[]>([]);
  const dismiss = useCallback((id: number) => setItems((all) => all.filter((n) => n.id !== id)), []);
  const notify = useCallback(
    (text: string, tone: NoticeItem["tone"] = "success") => {
      const id = nextId++;
      setItems((all) => [...all.slice(-2), { id, tone, text }]);
      setTimeout(() => dismiss(id), 6000);
    },
    [dismiss],
  );
  const value = useMemo(() => ({ notify }), [notify]);
  const list = useMemo(() => ({ items, dismiss }), [items, dismiss]);
  return (
    <NoticeContext value={value}>
      <NoticeListContext value={list}>{children}</NoticeListContext>
    </NoticeContext>
  );
}

export function useNotice(): NoticeValue {
  const value = use(NoticeContext);
  if (!value) throw new Error("useNotice must be used inside NoticeProvider");
  return value;
}

export function NoticeRegion() {
  const { items, dismiss } = use(NoticeListContext);
  return (
    <div
      role="status"
      aria-live="polite"
      className="pointer-events-none fixed right-4 bottom-4 z-50 flex w-[min(24rem,calc(100vw-2rem))] flex-col gap-2"
    >
      {items.map((n) => (
        <div
          key={n.id}
          className={cn(
            "pointer-events-auto flex items-start gap-2 rounded-md border bg-popover px-3 py-2.5 text-sm text-popover-foreground shadow-lg",
            n.tone === "success" && "border-healthy/40",
          )}
        >
          {n.tone === "success" ? (
            <CircleCheck aria-hidden className="mt-0.5 size-4 shrink-0 text-healthy-fg" />
          ) : (
            <Info aria-hidden className="mt-0.5 size-4 shrink-0 text-primary" />
          )}
          <span className="flex-1">{n.text}</span>
          <Button variant="ghost" size="icon" className="-my-1 size-6" aria-label="Dismiss" onClick={() => dismiss(n.id)}>
            <X aria-hidden />
          </Button>
        </div>
      ))}
    </div>
  );
}
