/**
 * Queues OCPP audit events in the browser and sends them in batches to
 * /api/ocpp-audit-logs, which writes them to the ocpp_audit_logs table.
 * Events are sent in order, so a reply never reaches the server before the
 * CALL it answers.
 */

import type { AuditEvent } from "./ocppAudit";

const ENDPOINT = "/api/ocpp-audit-logs";
const BATCH_SIZE = 200;
const FLUSH_MS = 500;
const RETRY_MS = 5_000;
const MAX_QUEUE = 5_000;

let queue: AuditEvent[] = [];
let timer: ReturnType<typeof setTimeout> | null = null;
let sending = false;
let disabled = false;
/** Events at the head of the queue that the current flush is sending. */
let inFlight = 0;

function schedule(delay: number) {
  if (!timer && !disabled) timer = setTimeout(flush, delay);
}

async function flush() {
  timer = null;
  if (sending || queue.length === 0) return;
  sending = true;
  const batch = queue.slice(0, BATCH_SIZE);
  inFlight = batch.length;
  let retry = false;
  try {
    const res = await fetch(ENDPOINT, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ events: batch }),
    });
    retry = res.status >= 500; // DB down: keep the batch and try again
    if (!retry) {
      queue = queue.slice(batch.length);
      if (res.status === 401) {
        console.warn("[ocpp-audit] not signed in — log batch dropped");
      }
      if ((await res.json().catch(() => ({}))).disabled) {
        disabled = true; // no DB configured on the server
        queue = [];
      }
    }
  } catch {
    retry = true; // network error
  } finally {
    sending = false;
    inFlight = 0;
  }
  if (queue.length > 0) schedule(retry ? RETRY_MS : 0);
}

/**
 * On tab close / navigation, send what is still queued. keepalive lets the
 * request outlive the page but browsers cap its body at 64 KB, so this sends
 * one request with as many events as fit (one request keeps them in order).
 */
function flushOnExit() {
  if (disabled || queue.length === 0) return;
  if (timer) {
    clearTimeout(timer);
    timer = null;
  }
  // Skip the batch a regular flush is already sending, so it isn't stored twice.
  let budget = 60_000;
  const chunk: AuditEvent[] = [];
  for (const event of queue.slice(inFlight, inFlight + BATCH_SIZE)) {
    const size = JSON.stringify(event).length + 1;
    if (size > budget) break;
    budget -= size;
    chunk.push(event);
  }
  if (chunk.length === 0) return;
  queue.splice(inFlight, chunk.length);
  fetch(ENDPOINT, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ events: chunk }),
    keepalive: true,
  }).catch(() => {});
}

if (typeof window !== "undefined") {
  window.addEventListener("pagehide", flushOnExit);
}

/** Queue one audit event. */
export function logAudit(event: AuditEvent) {
  if (disabled || typeof window === "undefined") return;
  if (queue.length >= MAX_QUEUE) queue.shift(); // cap memory, drop oldest
  queue.push(event);
  schedule(FLUSH_MS);
}
