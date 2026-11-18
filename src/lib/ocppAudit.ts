/**
 * Maps OCPP frames onto rows of the ocpp_audit_logs table.
 *
 * One row per exchange: the CALL [2] inserts it, and the CALLRESULT [3] /
 * CALLERROR [4] that answers it updates the same row. Pure functions only —
 * shared by the browser logger and the API route.
 */

export type AuditVersion = "1.6-J" | "2.0.1" | "2.1";
export type AuditDirection = "CS -> CSMS" | "CSMS -> CS";

/** A CALL was sent or received → insert a row. */
export interface AuditCall {
  kind: "call";
  stationId: string;
  ocppVersion: AuditVersion;
  direction: AuditDirection; // direction of the CALL
  messageId: string;
  actionName: string;
  subActionOrState: string | null;
  evseId: number | null;
  connectorId: number | null;
  requestPayload: unknown;
  /** When the CALL happened; also identifies the row for the reply. */
  createdAt: string;
}

/**
 * The CALL was answered (3 / 4), or never was (2: timeout / disconnect) →
 * update the row. Carries the CALL's fields so the row can still be created
 * if the CALL event itself was lost.
 */
export interface AuditReply extends Omit<AuditCall, "kind" | "requestPayload"> {
  kind: "reply";
  messageTypeId: 2 | 3 | 4;
  responseStatus: string | null;
  responsePayload: unknown;
  updatedAt: string;
}

export type AuditEvent = AuditCall | AuditReply;

type Obj = Record<string, unknown>;

const obj = (v: unknown): Obj =>
  v && typeof v === "object" && !Array.isArray(v) ? (v as Obj) : {};
const first = (v: unknown): Obj => (Array.isArray(v) ? obj(v[0]) : {});
const text = (v: unknown): string | null =>
  typeof v === "string" && v.length > 0 ? v.slice(0, 64) : null;
const smallint = (v: unknown): number | null =>
  typeof v === "number" && Number.isInteger(v) && v >= 0 && v <= 32767
    ? v
    : null;

/** "ocpp1.6" | "ocpp2.0.1" | "ocpp2.1" → the table's version labels. */
export function toAuditVersion(protocol: string): AuditVersion {
  if (protocol.includes("2.1")) return "2.1";
  if (protocol.includes("2.0")) return "2.0.1";
  return "1.6-J";
}

/**
 * sub_action_or_state: boot reason, heartbeat scenario, connector state, or
 * the most telling field of any other action.
 */
export function subActionOf(
  action: string,
  params: unknown,
  triggered: boolean,
): string | null {
  const p = obj(params);
  switch (action) {
    case "BootNotification":
      // 2.x carries a reason; 1.6 has none, so derive it.
      return text(p.reason) ?? (triggered ? "Triggered" : "PowerUp");
    case "Heartbeat":
      return triggered ? "Triggered" : "Periodic";
    case "StatusNotification":
      return text(p.connectorStatus) ?? text(p.status); // 2.x | 1.6
    case "TransactionEvent": {
      const event = text(p.eventType);
      const reason = text(p.triggerReason);
      return event && reason ? `${event}:${reason}`.slice(0, 64) : event;
    }
    case "MeterValues":
      // Sample.Periodic, Transaction.Begin, Trigger, ...
      return text(
        first(first(p.meterValue).sampledValue).context,
      );
    case "TriggerMessage":
    case "ExtendedTriggerMessage":
      return text(p.requestedMessage);
    case "ChangeAvailability":
      return text(p.type) ?? text(p.operationalStatus); // 1.6 | 2.x
    case "ChangeConfiguration":
      return text(p.key);
    case "DataTransfer":
      return text(p.messageId) ?? text(p.vendorId);
    case "SetChargingProfile":
      return text(
        obj(p.csChargingProfiles ?? p.chargingProfile).chargingProfilePurpose,
      );
    case "SendLocalList":
      return text(p.updateType);
    case "NotifyEvent":
      return text(first(p.eventData).trigger);
    default:
      // Reset.type, StopTransaction.reason, *StatusNotification.status, ...
      return (
        text(p.status) ??
        text(p.type) ??
        text(p.reason) ??
        text(p.requestedMessage)
      );
  }
}

/** evse_id / connector_id from the CALL payload (null when not present). */
export function locationOf(params: unknown) {
  const p = obj(params);
  const evse = obj(p.evse);
  return {
    evseId: smallint(p.evseId) ?? smallint(evse.id),
    connectorId: smallint(p.connectorId) ?? smallint(evse.connectorId),
  };
}

/** response_status for a CALLRESULT. */
export function resultStatusOf(
  action: string,
  result: unknown,
  request: unknown,
): string | null {
  const r = obj(result);
  const explicit =
    text(r.status) ??
    text(obj(r.idTagInfo).status) ?? // 1.6 Authorize / Start / StopTransaction
    text(obj(r.idTokenInfo).status); // 2.x Authorize / TransactionEvent
  if (explicit) return explicit;
  if (action === "Heartbeat") return "Online";
  if (action === "StatusNotification") {
    return text(obj(request).errorCode) ?? "NoError";
  }
  return null;
}

/** response_status when no reply ever came. */
export function noReplyStatusOf(action: string, err: unknown): string {
  if (action === "Heartbeat") return "Offline";
  return /timed out/i.test((err as Error)?.message ?? "")
    ? "Timeout"
    : "NoResponse";
}
