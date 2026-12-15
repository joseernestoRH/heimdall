export function LoginGate({ message, detail }: { message?: string; detail?: string }) {
  return (
    <main className="mx-auto flex min-h-dvh max-w-md flex-col justify-center gap-6 px-6">
      <div>
        <p className="text-sm uppercase tracking-wide text-muted-foreground">Heimdall</p>
        <h1 className="mt-2 text-3xl font-semibold tracking-tight">Sign in required</h1>
        <p className="mt-2 text-sm text-muted-foreground">
          {message ?? "Use your identity provider account to open the operations console."}
        </p>
      </div>
      {detail ? <p className="text-sm text-unhealthy-fg">{detail}</p> : null}
      <a
        href="/api/auth/login"
        className="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground"
      >
        Continue with Keycloak
      </a>
    </main>
  );
}
