import { FormEvent, useCallback, useEffect, useMemo, useState } from "react";
import {
  AdminStats,
  ApiError,
  EntityHistory,
  LeadDetail,
  LeadRow,
  fetchAdminStats,
  fetchEntityHistory,
  fetchLeadDetail,
  fetchLeads,
  updateLeadStatus,
} from "../api";
import { LanguageToggle, TranslationKey, useI18n } from "../i18n";

const TOKEN_STORAGE_KEY = "nextreach.admin_token";
const TIER_OPTIONS = ["", "Hot", "Warm", "Cold", "Junk"];
const INTENT_OPTIONS = ["pricing", "demo", "integration", "support", "partnership", "other"];
const STATUS_OPTIONS = ["new", "in_review", "closed"];
const SKELETON_ROW_COUNT = 6;
// Search fires server-side once typing pauses this long.
const SEARCH_DEBOUNCE_MS = 350;

type SortKey = "submitted_at" | "score";
type SortDirection = "asc" | "desc";

export function Admin() {
  const { t } = useI18n();
  const [token, setToken] = useState(localStorage.getItem(TOKEN_STORAGE_KEY) ?? "");
  const [leads, setLeads] = useState<LeadRow[]>([]);
  const [loading, setLoading] = useState(false);
  const [tierFilter, setTierFilter] = useState("");
  const [intentFilter, setIntentFilter] = useState("");
  const [statusFilter, setStatusFilter] = useState("");
  const [search, setSearch] = useState("");
  const [debouncedSearch, setDebouncedSearch] = useState("");
  const [todayOnly, setTodayOnly] = useState(true);
  const [stats, setStats] = useState<AdminStats | null>(null);
  const [history, setHistory] = useState<EntityHistory | null>(null);
  const [sortKey, setSortKey] = useState<SortKey>("submitted_at");
  const [sortDirection, setSortDirection] = useState<SortDirection>("desc");
  const [detail, setDetail] = useState<LeadDetail | null>(null);
  const [transcriptOpen, setTranscriptOpen] = useState(false);
  const [error, setError] = useState("");

  // A rejected token sends the user back to the login form instead of an
  // empty dashboard with an inline error.
  const handleRequestError = useCallback(
    (requestError: unknown, fallback: string) => {
      if (requestError instanceof ApiError && requestError.status === 401) {
        localStorage.removeItem(TOKEN_STORAGE_KEY);
        setToken("");
        setLeads([]);
        setDetail(null);
        setError(t("adminTokenInvalid"));
        return;
      }
      setError(requestError instanceof Error ? requestError.message : fallback);
    },
    [t],
  );

  const loadLeads = useCallback(async () => {
    if (!token) return;
    try {
      setError("");
      setLoading(true);
      const [leadRows, adminStats] = await Promise.all([
        fetchLeads(token, {
          tier: tierFilter,
          intent: intentFilter,
          status: statusFilter,
          search: debouncedSearch,
          todayOnly,
        }),
        fetchAdminStats(token),
      ]);
      setLeads(leadRows);
      setStats(adminStats);
    } catch (loadError) {
      handleRequestError(loadError, "failed to load leads");
    } finally {
      setLoading(false);
    }
  }, [token, tierFilter, intentFilter, statusFilter, debouncedSearch, todayOnly, handleRequestError]);

  useEffect(() => {
    void loadLeads();
  }, [loadLeads]);

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedSearch(search.trim()), SEARCH_DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [search]);

  // Esc peels layers back one at a time: transcript modal first, then drawer.
  useEffect(() => {
    if (!detail) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      if (transcriptOpen) {
        setTranscriptOpen(false);
        return;
      }
      setDetail(null);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [detail, transcriptOpen]);

  // Filters run server-side (plan §7 P3); only the sort is client-side.
  const visibleLeads = useMemo(() => {
    const direction = sortDirection === "asc" ? 1 : -1;
    return [...leads].sort((first, second) => {
      if (sortKey === "score") return (first.score - second.score) * direction;
      return (Date.parse(first.submitted_at) - Date.parse(second.submitted_at)) * direction;
    });
  }, [leads, sortKey, sortDirection]);

  const tierCounts = useMemo(() => {
    const counts = { Hot: 0, Warm: 0, Cold: 0 };
    for (const lead of leads) {
      if (lead.tier === "Hot" || lead.tier === "Warm" || lead.tier === "Cold") {
        counts[lead.tier] += 1;
      }
    }
    return counts;
  }, [leads]);

  function toggleSort(key: SortKey) {
    if (sortKey === key) {
      setSortDirection(sortDirection === "asc" ? "desc" : "asc");
      return;
    }
    setSortKey(key);
    setSortDirection("desc");
  }

  function handleTokenSubmit(event: FormEvent) {
    event.preventDefault();
    const input = (event.currentTarget as HTMLFormElement).elements.namedItem(
      "token",
    ) as HTMLInputElement;
    setError("");
    localStorage.setItem(TOKEN_STORAGE_KEY, input.value);
    setToken(input.value);
  }

  function signOut() {
    localStorage.removeItem(TOKEN_STORAGE_KEY);
    setToken("");
    setLeads([]);
  }

  async function openDetail(leadId: string) {
    try {
      setTranscriptOpen(false);
      setHistory(null);
      const loaded = await fetchLeadDetail(token, leadId);
      setDetail(loaded);
      if (loaded.lead.entity_id) {
        setHistory(await fetchEntityHistory(token, loaded.lead.entity_id));
      }
    } catch (detailError) {
      handleRequestError(detailError, "failed to load lead");
    }
  }

  function closeDetail() {
    setTranscriptOpen(false);
    setHistory(null);
    setDetail(null);
  }

  async function changeStatus(leadId: string, status: string) {
    try {
      await updateLeadStatus(token, leadId, status);
      await loadLeads();
      if (detail?.lead.id === leadId) {
        setDetail({ ...detail, lead: { ...detail.lead, status } });
      }
    } catch (statusError) {
      handleRequestError(statusError, "failed to update status");
    }
  }

  if (!token) {
    return (
      <div className="admin-login">
        <form onSubmit={handleTokenSubmit}>
          <span className="wordmark">
            Next<em>Reach</em>
          </span>
          <h1>{t("adminLoginTitle")}</h1>
          <p>{t("adminLoginHint")}</p>
          <input name="token" type="password" placeholder={t("adminTokenPlaceholder")} required autoFocus />
          {error && <p className="form-error">{error}</p>}
          <button type="submit">{t("adminEnter")}</button>
        </form>
      </div>
    );
  }

  return (
    <div className="admin">
      <header className="admin-topbar">
        <div>
          <h1>{t("adminTitle")}</h1>
          <p className="admin-subtitle">{t("adminSubtitle")}</p>
        </div>
        <div className="admin-topbar-actions">
          <LanguageToggle />
          <a className="ghost-link" href="/">
            NextReach ↗
          </a>
          <button className="ghost-button" onClick={signOut}>
            {t("adminLogout")}
          </button>
        </div>
      </header>

      <div className="stat-row">
        <StatTile value={stats?.today_total ?? leads.length} label={t("statTotal")} accent="total" />
        <StatTile value={stats?.tier_counts["Hot"] ?? tierCounts.Hot} label="Hot" accent="hot" />
        <StatTile value={stats?.tier_counts["Warm"] ?? tierCounts.Warm} label="Warm" accent="warm" />
        <StatTile value={stats?.tier_counts["Cold"] ?? tierCounts.Cold} label="Cold" accent="cold" />
      </div>

      {stats && (
        <div className="funnel-strip" aria-label={t("funnelTitle")}>
          <span className="funnel-title">{t("funnelTitle")}</span>
          <FunnelStep label={t("funnelSessions")} count={stats.funnel["session_created"] ?? 0} />
          <span className="funnel-arrow">→</span>
          <FunnelStep label={t("funnelEngaged")} count={stats.funnel["conversation_engaged"] ?? 0} />
          <span className="funnel-arrow">→</span>
          <FunnelStep label={t("funnelEmail")} count={stats.funnel["email_captured"] ?? 0} />
          <span className="funnel-arrow">→</span>
          <FunnelStep label={t("funnelFinalized")} count={stats.funnel["finalized"] ?? 0} />
          <span className="funnel-side">
            {t("funnelDeclined")}: {stats.funnel["email_declined"] ?? 0} · {t("funnelFallback")}:{" "}
            {stats.funnel["fallback_used"] ?? 0} · {t("funnelLockdown")}:{" "}
            {stats.funnel["offtopic_lockdown"] ?? 0} · Junk: {stats.tier_counts["Junk"] ?? 0}
          </span>
        </div>
      )}

      <div className="roster-toolbar">
        <label className="search-box">
          <SearchIcon />
          <input
            type="search"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            placeholder={t("searchPlaceholder")}
            aria-label={t("searchPlaceholder")}
          />
        </label>

        <div className="tier-segments" role="group" aria-label={t("colTier")}>
          {TIER_OPTIONS.map((tier) => (
            <button
              key={tier || "all"}
              className={tierFilter === tier ? "segment-active" : ""}
              onClick={() => setTierFilter(tier)}
            >
              {tier === "" ? t("allTiers") : tier}
            </button>
          ))}
        </div>

        <select value={intentFilter} onChange={(event) => setIntentFilter(event.target.value)}>
          <option value="">{t("allIntents")}</option>
          {INTENT_OPTIONS.map((intent) => (
            <option key={intent} value={intent}>
              {intent}
            </option>
          ))}
        </select>

        <select value={statusFilter} onChange={(event) => setStatusFilter(event.target.value)}>
          <option value="">{t("allStatuses")}</option>
          {STATUS_OPTIONS.map((status) => (
            <option key={status} value={status}>
              {t(statusKey(status))}
            </option>
          ))}
        </select>

        <label className="switch">
          <input
            type="checkbox"
            checked={todayOnly}
            onChange={(event) => setTodayOnly(event.target.checked)}
          />
          <span className="switch-track" aria-hidden="true" />
          {t("todayOnly")}
        </label>

        <button
          className={`ghost-button refresh-button ${loading ? "is-loading" : ""}`}
          onClick={() => void loadLeads()}
          aria-label={t("refresh")}
        >
          <RefreshIcon /> {t("refresh")}
        </button>
      </div>

      {error && <p className="form-error">{error}</p>}

      <div className="roster-card">
        <table className="lead-table">
          <thead>
            <tr>
              <th>
                <button className="sort-header" onClick={() => toggleSort("submitted_at")}>
                  {t("colSubmitted")} <SortMark active={sortKey === "submitted_at"} direction={sortDirection} />
                </button>
              </th>
              <th>{t("colName")}</th>
              <th>{t("colCompany")}</th>
              <th>{t("colIntent")}</th>
              <th>
                <button className="sort-header" onClick={() => toggleSort("score")}>
                  {t("colScore")} <SortMark active={sortKey === "score"} direction={sortDirection} />
                </button>
              </th>
              <th>{t("colStatus")}</th>
              <th>{t("colEmail")}</th>
              <th>{t("colSummary")}</th>
            </tr>
          </thead>
          <tbody>
            {loading &&
              Array.from({ length: SKELETON_ROW_COUNT }, (_, index) => (
                <tr key={`skeleton-${index}`} className="skeleton-row" aria-hidden="true">
                  {Array.from({ length: 8 }, (_, cell) => (
                    <td key={cell}>
                      <span className="skeleton" />
                    </td>
                  ))}
                </tr>
              ))}
            {!loading &&
              visibleLeads.map((lead) => (
                <tr key={lead.id} onClick={() => void openDetail(lead.id)}>
                  <td data-label={t("colSubmitted")} className="mono-cell">
                    {formatTime(lead.submitted_at, stats?.timezone)}
                  </td>
                  <td data-label={t("colName")}>{lead.name || "—"}</td>
                  <td data-label={t("colCompany")}>{lead.company || "—"}</td>
                  <td data-label={t("colIntent")}>
                    <span className="chip chip-intent">{lead.intent}</span>
                  </td>
                  <td data-label={t("colScore")}>
                    <span className={`tier-badge tier-${lead.tier.toLowerCase()}`}>
                      <i />
                      {lead.score} · {lead.tier}
                    </span>
                  </td>
                  <td data-label={t("colStatus")}>
                    <span className={`status-pill status-${lead.status}`}>{t(statusKey(lead.status))}</span>
                  </td>
                  <td data-label={t("colEmail")} className="mono-cell email-cell">
                    {lead.email}
                  </td>
                  <td data-label={t("colSummary")} className="summary-cell">
                    {lead.summary}
                  </td>
                </tr>
              ))}
            {!loading && visibleLeads.length === 0 && (
              <tr className="empty-row-wrap">
                <td colSpan={8}>
                  <div className="empty-state">
                    <InboxIcon />
                    <p>{t("emptyLeads")}</p>
                    <span>{t("emptyHint")}</span>
                  </div>
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>

      {detail && (
        <>
          <div className="modal-backdrop" onClick={closeDetail} />
          <div className="ticket-modal" role="dialog" aria-label={detail.lead.name || detail.lead.email}>
            <header className="modal-header ticket-header">
              <div>
                <h2>{detail.lead.name || detail.lead.email}</h2>
                <span className="ticket-sub mono-cell">{detail.lead.email}</span>
              </div>
              <button className="widget-close" onClick={closeDetail} aria-label={t("close")}>
                ×
              </button>
            </header>

            <div className="ticket-body">
            <dl className="drawer-facts">
              <div>
                <dt>{t("drawerWhy")}</dt>
                <dd>{detail.lead.summary || detail.problem || "—"}</dd>
              </div>
              <div>
                <dt>{t("drawerTier")}</dt>
                <dd className="drawer-score">
                  <span className={`tier-badge tier-${detail.lead.tier.toLowerCase()}`}>
                    <i />
                    {detail.lead.tier}
                  </span>
                  <span className="score-meter">
                    <span style={{ width: `${Math.min(detail.lead.score, 100)}%` }} />
                  </span>
                  <b>{detail.lead.score}</b>
                </dd>
              </div>
              <div>
                <dt>{t("drawerStatus")}</dt>
                <dd>
                  <select
                    value={detail.lead.status}
                    onChange={(event) => void changeStatus(detail.lead.id, event.target.value)}
                  >
                    {STATUS_OPTIONS.map((status) => (
                      <option key={status} value={status}>
                        {t(statusKey(status))}
                      </option>
                    ))}
                  </select>
                </dd>
              </div>
              {history && history.tickets.length > 1 && (
                <div>
                  <dt>
                    {t("drawerHistory")} ({history.tickets.length - 1})
                  </dt>
                  <dd className="history-list">
                    {history.tickets
                      .filter((ticket) => ticket.id !== detail.lead.id)
                      .map((ticket) => (
                        <button
                          key={ticket.id}
                          className="history-row"
                          onClick={() => void openDetail(ticket.id)}
                        >
                          <span className="mono-cell">
                            {formatTime(ticket.submitted_at, stats?.timezone)}
                          </span>
                          <span className="chip chip-intent">{ticket.intent}</span>
                          <span className={`status-pill status-${ticket.status}`}>
                            {t(statusKey(ticket.status))}
                          </span>
                          <span className={`tier-badge tier-${ticket.tier.toLowerCase()}`}>
                            <i />
                            {ticket.score}
                          </span>
                        </button>
                      ))}
                  </dd>
                </div>
              )}
              <div>
                <details className="score-details">
                  <summary>{t("drawerReasons")}</summary>
                  <div className="reason-chips">
                    {reasonList(detail.qualifiers).map((reason) => (
                      <span key={reason} className="chip chip-reason">
                        {reason}
                      </span>
                    ))}
                  </div>
                </details>
              </div>
              <div>
                <dt>{t("drawerReply")}</dt>
                <dd>
                  {detail.suggested_reply ? (
                    <div className="suggested-reply">
                      <p>{detail.suggested_reply}</p>
                      <button
                        className="ghost-button copy-button"
                        onClick={() => void navigator.clipboard.writeText(detail.suggested_reply)}
                      >
                        {t("copyReply")}
                      </button>
                    </div>
                  ) : (
                    <span className="enrich-note">
                      {detail.enrich_status === "needs_review" ? t("enrichFailed") : t("enrichPending")}
                    </span>
                  )}
                </dd>
              </div>
            </dl>

            </div>

            <footer className="ticket-footer">
              <button className="ghost-button transcript-button" onClick={() => setTranscriptOpen(true)}>
                <ChatBubbleIcon /> {t("viewTranscript")}
                <span className="transcript-count">{detail.transcript.length}</span>
              </button>
            </footer>
          </div>

          {transcriptOpen && (
            <>
              <div className="modal-backdrop stacked" onClick={() => setTranscriptOpen(false)} />
              <div className="transcript-modal" role="dialog" aria-label={t("drawerTranscript")}>
                <header className="modal-header">
                  <h3>{t("drawerTranscript")}</h3>
                  <button
                    className="widget-close"
                    onClick={() => setTranscriptOpen(false)}
                    aria-label={t("close")}
                  >
                    ×
                  </button>
                </header>
                <div className="modal-transcript">
                  {detail.transcript.map((message, index) => (
                    <div key={index} className={`bubble bubble-${message.role}`}>
                      {message.content}
                    </div>
                  ))}
                </div>
              </div>
            </>
          )}
        </>
      )}
    </div>
  );
}

function FunnelStep({ label, count }: { label: string; count: number }) {
  return (
    <span className="funnel-step">
      <b>{count}</b> {label}
    </span>
  );
}

function StatTile({ value, label, accent }: { value: number; label: string; accent: string }) {
  return (
    <div className={`stat-tile stat-${accent}`}>
      <span className="stat-value">{value}</span>
      <span className="stat-label">{label}</span>
    </div>
  );
}

function SortMark({ active, direction }: { active: boolean; direction: SortDirection }) {
  return (
    <span className={`sort-mark ${active ? "sort-on" : ""}`} aria-hidden="true">
      {active && direction === "asc" ? "↑" : "↓"}
    </span>
  );
}

function statusKey(status: string): TranslationKey {
  if (status === "in_review") return "status_in_review";
  if (status === "closed") return "status_closed";
  return "status_new";
}

// formatTime renders in the admin timezone (the one defining "Today"), so a
// late-night ticket never reads as yesterday while sitting in the Today view.
function formatTime(iso: string, timeZone?: string): string {
  return new Date(iso).toLocaleString([], {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    ...(timeZone ? { timeZone } : {}),
  });
}

function reasonList(qualifiers: Record<string, unknown>): string[] {
  const reasons = qualifiers["reasons"];
  if (Array.isArray(reasons) && reasons.length > 0) {
    return reasons.map(String);
  }
  return ["—"];
}

/* ---- inline icons ---- */

function SearchIcon() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" aria-hidden="true">
      <circle cx="11" cy="11" r="7" />
      <path d="m20 20-3.5-3.5" />
    </svg>
  );
}

function RefreshIcon() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M20 11a8 8 0 1 0-2.3 6" />
      <path d="M20 5v6h-6" />
    </svg>
  );
}

function ChatBubbleIcon() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M21 12a8 8 0 0 1-8 8H4l2.4-2.9A8 8 0 1 1 21 12Z" />
    </svg>
  );
}

function InboxIcon() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M4 4h16v12l-3 4H7l-3-4V4Z" />
      <path d="M4 13h5a3 3 0 0 0 6 0h5" />
    </svg>
  );
}
