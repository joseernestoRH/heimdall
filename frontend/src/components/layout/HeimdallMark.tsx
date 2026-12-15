import { cn } from "@/lib/utils";

// Original Heimdall mark: a watchtower beacon over a horizon line.
export function HeimdallMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" aria-hidden className={cn("shrink-0", className)}>
      <rect width="32" height="32" rx="8" className="fill-brand" />
      <path d="M16 6 L22 15 H10 Z" className="fill-white" opacity="0.95" />
      <rect x="13.5" y="15" width="5" height="9" rx="1" className="fill-white" opacity="0.85" />
      <path d="M6 25.5 H26" stroke="white" strokeWidth="2" strokeLinecap="round" opacity="0.7" />
      <circle cx="16" cy="11.5" r="1.6" className="fill-brand" />
    </svg>
  );
}
