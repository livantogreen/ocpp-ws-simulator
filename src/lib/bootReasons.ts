/**
 * BootNotification reasons (OCPP 2.0.1 / 2.1 BootReasonEnumType). OCPP 1.6
 * has no reason field; the simulator still tracks one so the audit log can
 * record why a 1.6 station booted.
 *
 * Kept out of ocppClient.ts so UI code can import it without pulling in the
 * whole OCPP client.
 */
export const BOOT_REASONS = [
  {
    value: "PowerUp",
    label: "Power up",
    hint: "First boot after mains power on / grid outage",
  },
  {
    value: "RemoteReset",
    label: "Remote reset",
    hint: "After a CSMS Reset command",
  },
  {
    value: "LocalReset",
    label: "Local reset",
    hint: "Technician pressed reset on the station",
  },
  {
    value: "FirmwareUpdate",
    label: "Firmware update",
    hint: "Verification reboot after a new firmware install",
  },
  {
    value: "ApplicationReset",
    label: "Application reset",
    hint: "Controller app restarted without an OS reboot",
  },
  {
    value: "ScheduledReset",
    label: "Scheduled reset",
    hint: "Pre-configured maintenance reset",
  },
  {
    value: "Triggered",
    label: "Triggered",
    hint: "Sent on request — no reboot",
  },
  {
    value: "Watchdog",
    label: "Watchdog",
    hint: "Watchdog timer detected a freeze",
  },
  {
    value: "Unknown",
    label: "Unknown",
    hint: "Boot reason could not be determined",
  },
] as const;

export type BootReason = (typeof BOOT_REASONS)[number]["value"];
