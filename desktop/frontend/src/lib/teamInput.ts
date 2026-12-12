export type TeamInput =
  | { kind: "schedule"; id: string; name: string; occurrence?: string }
  | { kind: "request"; agent: string; name: string; exchange: string; replyTo: string }
  | { kind: "reply"; agent: string; name: string; exchange: string; status: string };

// These are the three headers written by internal/team. A user-authored
// message or quoted XML inside a reply never enters this parser.
export function teamInputHeader(header: string): TeamInput | undefined {
  if (header.length > 2048) return;
  const request =
    /^<agent-message from="([^"\r\n]*)" agent="(a-[0-9a-f]{16})" exchange="(x-[0-9a-f]{16})" reply="(me|user)">$/.exec(
      header,
    );
  if (request)
    return { kind: "request", name: request[1], agent: request[2], exchange: request[3], replyTo: request[4] };
  const reply =
    /^<agent-reply from="([^"\r\n]*)" agent="(a-[0-9a-f]{16})" exchange="(x-[0-9a-f]{16})" status="(replied|failed|stopped|interrupted)"(?: code="(?:[^"\\\r\n]|\\.)*")?>$/.exec(
      header,
    );
  if (reply) return { kind: "reply", name: reply[1], agent: reply[2], exchange: reply[3], status: reply[4] };
  const task = /^<scheduled-task id="(s-[0-9a-f]{16})" name=("(?:[^"\\\r\n]|\\.)*")>$/.exec(header);
  if (!task) return;
  let name: string;
  try {
    name = JSON.parse(task[2]);
  } catch {
    name = task[2].slice(1, -1);
  }
  return { kind: "schedule", id: task[1], name };
}

// Only call with the canonical raw input of a host-originated message or
// a scheduler-authored group line. Discard the model-only suffix.
export function teamInputFrame(raw: string) {
  const end = raw.indexOf("\n");
  if (end < 0 || end > 2048) return;
  const header = raw.slice(0, end);
  const input = teamInputHeader(header);
  if (!input) return;
  const tag =
    input.kind === "schedule" ? "scheduled-task" : input.kind === "request" ? "agent-message" : "agent-reply";
  const close = raw.indexOf("\n</" + tag + ">\n", end + 1);
  if (close < 0) return;
  return { input, header, body: raw.slice(end + 1, close) };
}
