import { LoginGate } from "@/identity/LoginGate";
import { loginErrorDetail } from "@/identity/oidc/login-errors";

export const dynamic = "force-dynamic";

export default async function LoginPage({
  searchParams,
}: {
  searchParams: Promise<{ error?: string | string[] }>;
}) {
  const params = await searchParams;
  const raw = Array.isArray(params.error) ? params.error[0] : params.error;
  return <LoginGate detail={loginErrorDetail(raw)} />;
}
