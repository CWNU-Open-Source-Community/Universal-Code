import type { components } from "../api/schema";

type UsageStatistics = components["schemas"]["UsageStatistics"];

// One row per fact kind over a single column schema, so spreadsheet filters and
// pandas-style reads both work. Cost facts exist only at the totals level (the
// usage ledger prices globally), so per-day/model/session cost cells stay empty
// instead of pretending per-row pricing exists.
const usageCsvHeader = [
  "kind", "date", "provider", "model", "thread_id", "title", "last_activity_at",
  "input_tokens", "output_tokens", "cache_read_tokens", "cache_creation_tokens",
  "total_tokens", "calls", "usage_reported_calls", "cache_usage_reported_calls",
  "unassigned_calls",
  "cost_currency", "known_cost_usd", "priced_calls", "unpriced_calls", "untracked_calls",
  "report_scope", "report_thread_id", "report_period", "report_start_date", "report_end_date", "utc_offset_minutes",
] as const;

// A cell whose text starts with a formula trigger is evaluated by Excel, Sheets
// and LibreOffice when the CSV is opened, so a session titled "=HYPERLINK(...)"
// executes on read. RFC4180 quoting does not help: it governs parsing, not
// evaluation. A leading apostrophe forces the cell to text on import; numeric
// cells are never triggers, and a title that legitimately starts with "-" or
// "+" takes the same prefix as a hostile one.
const csvFormulaTrigger = /^[\s\u0000-\u001F\u007F]*[=+\-@]/u;

function csvField(value: string | number): string {
  const raw = typeof value === "string" && csvFormulaTrigger.test(value) ? `'${value}` : String(value);
  return /[",\r\n]/u.test(raw) ? `"${raw.replace(/"/gu, '""')}"` : raw;
}

function csvRow(values: readonly (string | number)[]): string {
  return values.map(csvField).join(",");
}

function tokenColumns(usage: UsageStatistics["totals"]): (string | number)[] {
  return [usage.input_tokens, usage.output_tokens, usage.cache_read_tokens, usage.cache_creation_tokens,
    usage.total_tokens, usage.calls, usage.usage_reported_calls, usage.cache_usage_reported_calls];
}

const emptyCost = (cost: UsageStatistics["cost"]): (string | number)[] =>
  [cost.currency, (cost.known_cost_micros / 1_000_000).toFixed(6), cost.priced_calls, cost.unpriced_calls, cost.untracked_calls];

// unassigned_calls plus the five cost columns, which only the totals row fills.
const noFacts = ["", "", "", "", "", ""] as const;

// The ledger prices globally in USD (known_cost_micros sums only priced USD
// settlements), so the known_cost_usd column is denominated in USD by
// construction; cost_currency records that currency for downstream readers.

// The exported CSV mirrors the loaded usage projection exactly; it adds no
// derived numbers beyond formatting known_cost_micros into USD decimals.
export function formatUsageCsv(data: UsageStatistics, threadID = ""): string {
  // Appending rather than reshuffling fields keeps all existing fact columns at
  // their original positions. The metadata travels with filtered/sorted rows.
  const scope = [threadID ? "thread" : "all_chats", threadID, data.period, data.start_date, data.end_date, data.utc_offset_minutes];
  const fact = (columns: (string | number)[]) => csvRow([...columns, ...scope]);
  const rows: string[] = [csvRow(usageCsvHeader)];
  rows.push(fact(["totals", "", "", "", "", "", "", ...tokenColumns(data.totals), data.unassigned_calls, ...emptyCost(data.cost)]));
  for (const day of data.days) {
    rows.push(fact(["day", day.date, "", "", "", "", "", ...tokenColumns(day.usage), ...noFacts]));
  }
  for (const model of data.models) {
    rows.push(fact(["model", "", model.provider, model.model, "", "", "", ...tokenColumns(model.usage), ...noFacts]));
  }
  for (const session of data.recent_sessions) {
    rows.push(fact(["session", "", "", "", session.thread_id, session.title, session.last_activity_at,
      ...tokenColumns(session.usage), ...noFacts]));
  }
  return `${rows.join("\r\n")}\r\n`;
}

// Short, filesystem-safe labels avoid putting chat titles or raw IDs in a
// download's name. This is a display tag, not an identity or security check;
// the full scope is retained in the CSV.
function threadFileTag(id: string): string {
  let tag = 0xcbf29ce484222325n;
  for (const byte of new TextEncoder().encode(id)) {
    tag = BigInt.asUintN(64, (tag ^ BigInt(byte)) * 0x100000001b3n);
  }
  return tag.toString(16).padStart(16, "0");
}

export function usageCsvFilename(data: UsageStatistics, threadID = ""): string {
  const suffix = threadID ? `-chat-${threadFileTag(threadID)}` : "";
  return `universal-code-usage-${data.period}-${data.start_date}_${data.end_date}${suffix}.csv`;
}
