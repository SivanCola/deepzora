// Wall-clock controls must not use the computer's implicit time zone.
// Keep IANA zone IDs in storage so the Go scheduler owns future DST rules.
export const deviceZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

export function scheduleZones(saved: string) {
  const supported =
    (Intl as typeof Intl & { supportedValuesOf?: (key: "timeZone") => string[] }).supportedValuesOf?.("timeZone") ??
    [];
  return Array.from(new Set([saved, deviceZone(), "UTC", ...supported]))
    .filter(Boolean)
    .map((value) => ({ value, label: value }));
}

function partsFormatter(timeZone: string) {
  return new Intl.DateTimeFormat("en-CA", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  });
}

function localMinute(formatter: Intl.DateTimeFormat, ms: number) {
  const parts = Object.fromEntries(formatter.formatToParts(ms).map(({ type, value }) => [type, value]));
  return parts.year.padStart(4, "0") + "-" + parts.month + "-" + parts.day + "T" + parts.hour + ":" + parts.minute;
}

export function scheduleLocalValue(instant: string, timeZone: string) {
  if (!instant || instant.startsWith("0001-")) return "";
  try {
    return localMinute(partsFormatter(timeZone), Date.parse(instant));
  } catch {
    return "";
  }
}

export function scheduleDateTime(instant: string, timeZone: string) {
  return scheduleLocalValue(instant, timeZone).replace("T", " ");
}

type Selection = { instant: string; error?: never } | { instant?: never; error: "missing" | "gap" | "overlap" };

// Check candidate offsets on both sides of a possible clock change, then
// round-trip each one. A gap gives zero matches and a fold gives two.
export function resolveScheduleTime(value: string, timeZone: string): Selection {
  if (!/^\d{4}-\d\d-\d\dT\d\d:\d\d$/.test(value)) return { error: "missing" };
  const wall = Date.parse(value + ":00Z");
  if (!Number.isFinite(wall)) return { error: "missing" };
  try {
    const formatter = partsFormatter(timeZone);
    const matches = new Set<number>();
    for (const delta of [-36, 0, 36]) {
      const sample = wall + delta * 3600000;
      const offset = Date.parse(localMinute(formatter, sample) + ":00Z") - sample;
      const candidate = wall - offset;
      if (localMinute(formatter, candidate) === value) matches.add(candidate);
    }
    if (matches.size !== 1) return { error: matches.size ? "overlap" : "gap" };
    return { instant: new Date([...matches][0]).toISOString() };
  } catch {
    return { error: "gap" };
  }
}
