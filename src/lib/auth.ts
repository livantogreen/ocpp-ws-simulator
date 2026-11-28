/**
 * Sign-in gate helpers. Sessions are issued and verified by the Go backend
 * (backend/); the browser reaches it through the /api rewrite in next.config.ts.
 */

export const isAuthEnabled = () => process.env.ALLOW_AUTH === "true";

/** Where the Go API listens, as seen from the Next.js server. */
export const backendUrl = () =>
  (process.env.BACKEND_URL || "http://localhost:8080").replace(/\/$/, "");

/** Ask the backend whether the request's session cookie is valid (SSR only). */
export async function hasSession(cookieHeader: string): Promise<boolean> {
  if (!cookieHeader) return false;
  try {
    const res = await fetch(`${backendUrl()}/api/auth/check`, {
      headers: { cookie: cookieHeader },
      cache: "no-store",
      signal: AbortSignal.timeout(3_000),
    });
    return res.ok;
  } catch {
    return false;
  }
}
