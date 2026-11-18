import { cookies } from "next/headers";
import { type NextRequest, NextResponse } from "next/server";
import type { PoolClient } from "pg";
import { AUTH_COOKIE, hasSession, isAuthEnabled } from "@/lib/auth";
import { getPool, isDbEnabled } from "@/lib/db";
import type { AuditCall, AuditEvent, AuditReply } from "@/lib/ocppAudit";

const MAX_EVENTS = 200;
const MAX_PAYLOAD_CHARS = 256 * 1024;

const str = (v: unknown, max = 64): v is string =>
  typeof v === "string" && v.length > 0 && v.length <= max;
const optStr = (v: unknown) => v === null || str(v);
const optSmallint = (v: unknown) =>
  v === null ||
  (typeof v === "number" && Number.isInteger(v) && v >= 0 && v <= 32767);
const isTime = (v: unknown) =>
  typeof v === "string" && !Number.isNaN(Date.parse(v));

/** Fields shared by calls and replies (they mirror the table's checks). */
const hasRowFields = (e: Partial<AuditCall>) =>
  str(e.stationId) &&
  (e.ocppVersion === "1.6-J" ||
    e.ocppVersion === "2.0.1" ||
    e.ocppVersion === "2.1") &&
  (e.direction === "CS -> CSMS" || e.direction === "CSMS -> CS") &&
  str(e.messageId) &&
  str(e.actionName) &&
  optStr(e.subActionOrState) &&
  optSmallint(e.evseId) &&
  optSmallint(e.connectorId) &&
  isTime(e.createdAt);

const isValid = (v: unknown): v is AuditEvent => {
  if (!v || typeof v !== "object") return false;
  const e = v as Omit<Partial<AuditReply>, "kind"> & { kind?: unknown };
  if (!hasRowFields(e as Partial<AuditCall>)) return false;
  if (e.kind === "call") return true;
  return (
    e.kind === "reply" &&
    (e.messageTypeId === 2 || e.messageTypeId === 3 || e.messageTypeId === 4) &&
    optStr(e.responseStatus) &&
    isTime(e.updatedAt)
  );
};

/** Serialise a payload for jsonb, or null if it can't be stored. */
const toJson = (payload: unknown): string | null => {
  try {
    const json = JSON.stringify(payload ?? {});
    // Postgres jsonb rejects the NUL character.
    if (json.length > MAX_PAYLOAD_CHARS || json.includes("\\u0000")) {
      return null;
    }
    return json;
  } catch {
    return null;
  }
};

/**
 * Errors worth retrying: the DB is unreachable or shutting down. Anything
 * else (bad data, missing table) would fail the same way on every retry.
 */
const isTransient = (err: unknown) => {
  const code = (err as { code?: string }).code ?? "";
  return (
    ["ECONNREFUSED", "ECONNRESET", "ETIMEDOUT", "ENOTFOUND", "EAI_AGAIN"].includes(
      code,
    ) ||
    code.startsWith("08") || // connection exception
    code.startsWith("57P") || // admin shutdown / cannot connect now
    code === "53300" || // too many connections
    /timeout|terminated/i.test((err as Error).message ?? "")
  );
};

// A row is identified by station + message id + action + the CALL's time:
// message ids can repeat (1.6 counters restart), the CALL time can't.
// The NOT EXISTS makes a retried batch harmless.
const INSERT_CALL = `
  INSERT INTO ocpp_audit_logs
    (station_id, ocpp_version, direction, message_type_id, message_id,
     action_name, sub_action_or_state, evse_id, connector_id,
     request_payload, created_at, updated_at)
  SELECT $1::varchar, $2::varchar, $3::varchar, 2, $4::varchar, $5::varchar,
         $6::varchar, $7::smallint, $8::smallint, $9::jsonb,
         $10::timestamptz, $10::timestamptz
  WHERE NOT EXISTS (
    SELECT 1 FROM ocpp_audit_logs
    WHERE station_id = $1 AND message_id = $4 AND action_name = $5
      AND created_at = $10)`;

const UPDATE_REPLY = `
  UPDATE ocpp_audit_logs
  SET message_type_id = $5, response_status = $6,
      response_payload = $7::jsonb, updated_at = $8
  WHERE id = (
    SELECT id FROM ocpp_audit_logs
    WHERE station_id = $1 AND message_id = $2 AND action_name = $3
      AND created_at = $4
    ORDER BY id DESC LIMIT 1)`;

// The CALL event was lost (queue overflow, signed out): keep the reply anyway.
const INSERT_REPLY = `
  INSERT INTO ocpp_audit_logs
    (station_id, ocpp_version, direction, message_type_id, message_id,
     action_name, sub_action_or_state, evse_id, connector_id,
     response_status, response_payload, created_at, updated_at)
  VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12, $13)`;

async function write(db: PoolClient, e: AuditEvent) {
  if (e.kind === "call") {
    const request = toJson(e.requestPayload) ?? "{}";
    await db.query(INSERT_CALL, [
      e.stationId,
      e.ocppVersion,
      e.direction,
      e.messageId,
      e.actionName,
      e.subActionOrState,
      e.evseId,
      e.connectorId,
      request,
      e.createdAt,
    ]);
    return;
  }

  const response = toJson(e.responsePayload) ?? "{}";
  const updated = await db.query(UPDATE_REPLY, [
    e.stationId,
    e.messageId,
    e.actionName,
    e.createdAt,
    e.messageTypeId,
    e.responseStatus,
    response,
    e.updatedAt,
  ]);
  if (updated.rowCount === 0) {
    await db.query(INSERT_REPLY, [
      e.stationId,
      e.ocppVersion,
      e.direction,
      e.messageTypeId,
      e.messageId,
      e.actionName,
      e.subActionOrState,
      e.evseId,
      e.connectorId,
      e.responseStatus,
      response,
      e.createdAt,
      e.updatedAt,
    ]);
  }
}

/** Store a batch of OCPP audit events in ocpp_audit_logs, in order. */
export async function POST(req: NextRequest) {
  if (!isDbEnabled()) return NextResponse.json({ disabled: true });

  if (isAuthEnabled()) {
    const session = (await cookies()).get(AUTH_COOKIE)?.value;
    if (!hasSession(session)) {
      return NextResponse.json({ error: "Unauthorized" }, { status: 401 });
    }
  }

  const body = await req.json().catch(() => null);
  const events: AuditEvent[] = Array.isArray(body?.events)
    ? body.events.slice(0, MAX_EVENTS).filter(isValid)
    : [];
  if (events.length === 0) return NextResponse.json({ stored: 0 });

  let db: PoolClient | undefined;
  try {
    db = await getPool().connect();
    await db.query("BEGIN");
    for (const e of events) await write(db, e);
    await db.query("COMMIT");
    return NextResponse.json({ stored: events.length });
  } catch (err) {
    await db?.query("ROLLBACK").catch(() => {});
    const transient = isTransient(err);
    console.error(
      `[ocpp-audit] write failed (${transient ? "will retry" : "batch dropped"}):`,
      (err as Error).message,
    );
    // 503 → client keeps the batch and retries; 422 → client drops it.
    return NextResponse.json(
      { error: "Database error" },
      { status: transient ? 503 : 422 },
    );
  } finally {
    db?.release();
  }
}
