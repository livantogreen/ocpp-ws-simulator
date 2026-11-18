import { Pool } from "pg";

// Server-only: imported by route handlers, never by client code.

export const isDbEnabled = () =>
  Boolean(process.env.POSTGRES_HOST) && process.env.DB_LOGGING !== "false";

// Keep one pool across dev hot-reloads.
const g = globalThis as unknown as { pgPool?: Pool };

export function getPool(): Pool {
  if (!g.pgPool) {
    g.pgPool = new Pool({
      host: process.env.POSTGRES_HOST,
      port: Number(process.env.POSTGRES_PORT ?? 5432),
      user: process.env.POSTGRES_USER,
      password: process.env.POSTGRES_PASSWORD,
      database: process.env.POSTGRES_DB,
      ssl:
        process.env.POSTGRES_SSLMODE === "require"
          ? { rejectUnauthorized: false }
          : false,
      max: 10,
      connectionTimeoutMillis: 5_000,
    });
    // Without this, a dropped idle connection crashes the server.
    g.pgPool.on("error", (err) => console.error("[db]", err.message));
  }
  return g.pgPool;
}
