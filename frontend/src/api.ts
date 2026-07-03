// API client for the Go backend. The chat stream follows the plan §3 SSE
// contract; POST bodies rule out EventSource, so we parse the stream from
// fetch + ReadableStream.

export type ChatRole = "user" | "assistant";

export interface ChatMessage {
  role: ChatRole;
  content: string;
}

export interface SessionInfo {
  session_id: string;
  conversation_id: string;
  status?: string;
  messages?: ChatMessage[];
  has_open_request?: boolean;
}

export interface StreamHandlers {
  onText: (delta: string) => void;
  onTool: (name: string, status: "start" | "done") => void;
  onDone: (conversationStatus: string, ticketId?: string) => void;
  onError: (message: string) => void;
}

export interface LeadRow {
  id: string;
  entity_id: string;
  submitted_at: string;
  name: string;
  company: string;
  email: string;
  intent: string;
  urgency: string;
  tier: string;
  score: number;
  status: string;
  summary: string;
}

export interface LeadDetail {
  lead: LeadRow;
  problem: string;
  qualifiers: Record<string, unknown>;
  suggested_reply: string;
  enrich_status: "pending" | "ok" | "needs_review";
  transcript: { role: string; content: string; created_at: string }[];
}

const SESSION_STORAGE_KEY = "nextreach.session_id";

// Input limits, mirrored from the server: bodies are capped at 4 KB
// (maxMessageBytes), so 900 chars × worst-case 4-byte UTF-8 + JSON overhead
// stays safely inside it. Email length follows RFC 5321.
export const MAX_MESSAGE_CHARS = 900;
export const MAX_EMAIL_CHARS = 254;

// ApiError keeps the HTTP status so callers can react to 401 vs the rest.
export class ApiError extends Error {
  constructor(
    public readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

async function parseErrorBody(response: Response): Promise<string> {
  try {
    const body = await response.json();
    return body?.error?.message ?? response.statusText;
  } catch {
    return response.statusText;
  }
}

export async function ensureSession(): Promise<SessionInfo> {
  const storedId = localStorage.getItem(SESSION_STORAGE_KEY);
  if (storedId) {
    const response = await fetch(`/api/chat/sessions/${storedId}`);
    if (response.ok) {
      return (await response.json()) as SessionInfo;
    }
  }
  const created = await fetch("/api/chat/sessions", { method: "POST" });
  if (!created.ok) {
    throw new Error(await parseErrorBody(created));
  }
  const session = (await created.json()) as SessionInfo;
  localStorage.setItem(SESSION_STORAGE_KEY, session.session_id);
  return session;
}

// streamStallMs aborts a stream that produced no bytes for this long. The
// server bounds a turn at 2 minutes; this fires only when that safety net
// never reaches us (dead proxy, dropped connection), so dots can't spin forever.
const streamStallMs = 150_000;

export async function streamMessage(
  sessionId: string,
  content: string,
  language: string,
  handlers: StreamHandlers,
): Promise<void> {
  const aborter = new AbortController();
  let stallTimer = window.setTimeout(() => aborter.abort(), streamStallMs);
  const resetStallTimer = () => {
    window.clearTimeout(stallTimer);
    stallTimer = window.setTimeout(() => aborter.abort(), streamStallMs);
  };

  try {
    const response = await fetch(`/api/chat/sessions/${sessionId}/messages`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ content, language }),
      signal: aborter.signal,
    });
    if (!response.ok || !response.body) {
      handlers.onError(await parseErrorBody(response));
      return;
    }

    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";

    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      resetStallTimer();
      buffer += decoder.decode(value, { stream: true });

      let separatorIndex: number;
      while ((separatorIndex = buffer.indexOf("\n\n")) >= 0) {
        const rawEvent = buffer.slice(0, separatorIndex);
        buffer = buffer.slice(separatorIndex + 2);
        dispatchSSEEvent(rawEvent, handlers);
      }
    }
  } catch (streamError) {
    handlers.onError(
      aborter.signal.aborted
        ? "assistant timed out"
        : streamError instanceof Error
          ? streamError.message
          : "stream failed",
    );
  } finally {
    window.clearTimeout(stallTimer);
  }
}

function dispatchSSEEvent(rawEvent: string, handlers: StreamHandlers): void {
  let eventName = "";
  let data = "";
  for (const line of rawEvent.split("\n")) {
    if (line.startsWith("event: ")) eventName = line.slice(7).trim();
    if (line.startsWith("data: ")) data = line.slice(6);
  }
  if (!eventName || !data) return;

  let payload;
  try {
    payload = JSON.parse(data);
  } catch {
    return; // one malformed event must not kill the whole stream
  }
  switch (eventName) {
    case "text":
      handlers.onText(payload.delta ?? "");
      break;
    case "tool":
      handlers.onTool(payload.name ?? "", payload.status ?? "start");
      break;
    case "done":
      handlers.onDone(payload.conversation_status ?? "active", payload.ticket_id);
      break;
    case "error":
      handlers.onError(payload.message ?? "assistant unavailable");
      break;
  }
}

export async function submitFallbackForm(
  sessionId: string,
  email: string,
  message: string,
): Promise<string> {
  const response = await fetch(`/api/chat/sessions/${sessionId}/finalize`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email, message }),
  });
  if (!response.ok) {
    throw new Error(await parseErrorBody(response));
  }
  const body = await response.json();
  return body.ticket_id as string;
}

// --- Admin ---

function adminHeaders(token: string): HeadersInit {
  return { Authorization: `Bearer ${token}`, "Content-Type": "application/json" };
}

export interface LeadQuery {
  tier: string;
  intent: string;
  status: string;
  search: string;
  todayOnly: boolean;
}

export interface AdminStats {
  today_total: number;
  tier_counts: Record<string, number>;
  funnel: Record<string, number>;
  timezone: string;
}

export interface EntityHistory {
  email: string;
  name: string;
  company: string;
  first_seen: string;
  tickets: LeadRow[];
}

export async function fetchLeads(token: string, query: LeadQuery): Promise<LeadRow[]> {
  const parameters = new URLSearchParams();
  if (query.tier) parameters.set("tier", query.tier);
  if (query.intent) parameters.set("intent", query.intent);
  if (query.status) parameters.set("status", query.status);
  if (query.search) parameters.set("search", query.search);
  if (!query.todayOnly) parameters.set("date", "all");
  const response = await fetch(`/api/admin/leads?${parameters}`, { headers: adminHeaders(token) });
  if (!response.ok) {
    throw new ApiError(response.status, await parseErrorBody(response));
  }
  const body = await response.json();
  return body.leads as LeadRow[];
}

export async function fetchAdminStats(token: string): Promise<AdminStats> {
  const response = await fetch("/api/admin/stats", { headers: adminHeaders(token) });
  if (!response.ok) {
    throw new ApiError(response.status, await parseErrorBody(response));
  }
  return (await response.json()) as AdminStats;
}

export async function fetchEntityHistory(token: string, entityId: string): Promise<EntityHistory> {
  const response = await fetch(`/api/admin/entities/${entityId}`, { headers: adminHeaders(token) });
  if (!response.ok) {
    throw new ApiError(response.status, await parseErrorBody(response));
  }
  return (await response.json()) as EntityHistory;
}

export async function fetchLeadDetail(token: string, leadId: string): Promise<LeadDetail> {
  const response = await fetch(`/api/admin/leads/${leadId}`, { headers: adminHeaders(token) });
  if (!response.ok) {
    throw new ApiError(response.status, await parseErrorBody(response));
  }
  return (await response.json()) as LeadDetail;
}

export async function updateLeadStatus(token: string, leadId: string, status: string): Promise<void> {
  const response = await fetch(`/api/admin/leads/${leadId}`, {
    method: "PATCH",
    headers: adminHeaders(token),
    body: JSON.stringify({ status }),
  });
  if (!response.ok) {
    throw new ApiError(response.status, await parseErrorBody(response));
  }
}
