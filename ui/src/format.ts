const inr = new Intl.NumberFormat("en-IN", { style: "currency", currency: "INR", minimumFractionDigits: 2 });

/** 123456.5 -> ₹1,23,456.50 */
export const formatRupees = (n: number) => inr.format(n);

/** 2026-03-04 -> 04 Mar 2026 (no timezone shifts: parsed manually) */
export function formatDate(iso: string): string {
  const [y, m, d] = iso.split("-").map(Number);
  if (!y || !m || !d) return iso;
  return new Date(Date.UTC(y, m - 1, d)).toLocaleDateString("en-GB", {
    day: "2-digit", month: "short", year: "numeric", timeZone: "UTC",
  });
}

export const todayISO = () => {
  const d = new Date();
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
};

export const paymentLabel = (m: string | null) =>
  m ? m.split("_").map((w) => w[0] + w.slice(1).toLowerCase()).join(" ").replace("Upi", "UPI") : "";

/** First day of the month containing `today` (YYYY-MM-DD). */
export const monthStartISO = (today = todayISO()) => today.slice(0, 8) + "01";

export const isCardType = (t: string) => t === "CREDIT_CARD" || t === "DEBIT_CARD";

/** Client-side check of the payment method form (the server re-validates). */
export function validatePaymentMethod(f: { type: string; bankName: string; last4: string }): Record<string, string> {
  const e: Record<string, string> = {};
  if (!f.type) e.type = "Select a type";
  if (isCardType(f.type)) {
    if (!f.bankName.trim()) e.bankName = "Bank name is required for cards";
    // the last four digits are optional; when given they must be exactly four digits
    if (f.last4.trim() && !/^\d{4}$/.test(f.last4.trim())) e.last4 = "Enter exactly 4 digits";
  }
  return e;
}

/** True when an expiry date (YYYY-MM-DD) is before today. */
export const isExpired = (expiry: string | null, today = todayISO()) => Boolean(expiry) && (expiry as string) < today;

const AMOUNT_RE = /^\d+(\.\d{1,2})?$/;

export type LengthMode = "count" | "date";

/** How a series ends: after N entries, or on a date. */
export interface LengthInput {
  mode: LengthMode;
  occurrences: string;
  endDate: string;
  frequency: "WEEKLY" | "MONTHLY";
}

export interface FormValues {
  date: string; amount: string; categoryId: string; subcategoryId: string;
  /** present only when "repeat" is ticked */
  recurring?: LengthInput;
}

export const MAX_OCCURRENCES = 52;
export const MAX_SERIES_YEARS = 2;
export const MIN_OCCURRENCES = 2;

/** Mirrors the backend's date generation so the UI can preview it. */
export function occurrenceDates(startISO: string, frequency: "WEEKLY" | "MONTHLY", n: number): string[] {
  const [y, m, d] = startISO.split("-").map(Number);
  if (!y || !m || !d) return [];
  const p = (x: number) => String(x).padStart(2, "0");
  return Array.from({ length: n }, (_, i) => {
    if (frequency === "WEEKLY") {
      const dt = new Date(Date.UTC(y, m - 1, d + 7 * i));
      return `${dt.getUTCFullYear()}-${p(dt.getUTCMonth() + 1)}-${p(dt.getUTCDate())}`;
    }
    const first = new Date(Date.UTC(y, m - 1 + i, 1));
    const last = new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 0)).getUTCDate();
    return `${first.getUTCFullYear()}-${p(first.getUTCMonth() + 1)}-${p(Math.min(d, last))}`;
  });
}

/** Client-side validation of the required fields. Returns field -> message. */
export function validateExpense(v: FormValues): Record<string, string> {
  const e: Record<string, string> = {};
  if (!v.date) e.date = "Date is required";
  if (!v.amount.trim()) e.amount = "Amount is required";
  else if (!AMOUNT_RE.test(v.amount.trim())) e.amount = "Enter a valid amount (max 2 decimals)";
  else if (Number(v.amount) <= 0) e.amount = "Amount must be greater than 0";
  if (!v.categoryId) e.categoryId = "Category is required";
  if (!v.subcategoryId) e.subcategoryId = "Subcategory is required";
  if (v.recurring && v.date) {
    const r = resolveLength(v.date, v.recurring);
    if (r.error) e[v.recurring.mode === "count" ? "occurrences" : "endDate"] = r.error;
  }
  return e;
}

const pad = (n: number) => String(n).padStart(2, "0");
const iso = (y: number, m: number, d: number) => `${y}-${pad(m)}-${pad(d)}`;

/** Adds whole months to an ISO date, clamping the day to the month length. */
function addMonths(startISO: string, months: number): string {
  const [y, m, d] = startISO.split("-").map(Number);
  const first = new Date(Date.UTC(y, m - 1 + months, 1));
  const last = new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 0)).getUTCDate();
  return iso(first.getUTCFullYear(), first.getUTCMonth() + 1, Math.min(d, last));
}

/** Latest allowed end date: two years after the start date. */
export const maxEndDate = (startISO: string) => addMonths(startISO, 12 * MAX_SERIES_YEARS);

/** The i-th scheduled date (ISO strings compare correctly with < and >). */
export function occurrenceDate(startISO: string, frequency: "WEEKLY" | "MONTHLY", i: number): string {
  return occurrenceDates(startISO, frequency, i + 1)[i];
}

/** Number of scheduled dates on or before end (capped at MAX_OCCURRENCES + 1). */
export function occurrencesUntil(startISO: string, frequency: "WEEKLY" | "MONTHLY", endISO: string): number {
  let n = 0;
  while (n <= MAX_OCCURRENCES && occurrenceDate(startISO, frequency, n) <= endISO) n++;
  return n;
}

/** Turns the "after N times / on date" input into an entry count, or an error message. */
export function resolveLength(startISO: string, l: LengthInput): { count?: number; error?: string } {
  if (l.mode === "count") {
    const n = l.occurrences.trim();
    if (!/^\d+$/.test(n)) return { error: "Enter a whole number" };
    const c = Number(n);
    if (c < MIN_OCCURRENCES || c > MAX_OCCURRENCES) return { error: `Must be between ${MIN_OCCURRENCES} and ${MAX_OCCURRENCES}` };
    return { count: c };
  }
  if (!l.endDate) return { error: "End date is required" };
  const max = maxEndDate(startISO);
  if (l.endDate > max) return { error: `Must be within ${MAX_SERIES_YEARS} years of the start date (latest ${formatDate(max)})` };
  const c = occurrencesUntil(startISO, l.frequency, l.endDate);
  if (c < MIN_OCCURRENCES) return { error: `Must be on or after ${formatDate(occurrenceDate(startISO, l.frequency, 1))} (at least ${MIN_OCCURRENCES} entries)` };
  if (c > MAX_OCCURRENCES) return { error: `Would create more than ${MAX_OCCURRENCES} entries — choose an earlier end date` };
  return { count: c };
}

/** The category types, in the order the dropdowns list them. */
export const CATEGORY_TYPES = ["INCOME", "EXPENSE", "INVESTMENT"] as const;
export const typeLabel = (t?: string) => (t === "INCOME" ? "Income" : t === "INVESTMENT" ? "Investment" : "Expense");

/** "+₹1,000.00" for income, plain otherwise. */
export const signedAmount = (n: number, t?: string) => (t === "INCOME" ? "+" : "") + formatRupees(n);

/** 4500 -> ₹4.5K, 250000 -> ₹2.5L, 12000000 -> ₹1.2Cr (axis labels) */
export function compactRupees(n: number): string {
  const sign = n < 0 ? "-" : "";
  const v = Math.abs(n);
  const f = (x: number, unit: string) => `${sign}₹${(Math.round(x * 10) / 10).toString()}${unit}`;
  if (v >= 1e7) return f(v / 1e7, "Cr");
  if (v >= 1e5) return f(v / 1e5, "L");
  if (v >= 1e3) return f(v / 1e3, "K");
  return `${sign}₹${Math.round(v)}`;
}

/** 2026-03 -> "Mar 26" */
export function formatMonth(ym: string): string {
  const [y, m] = ym.split("-").map(Number);
  if (!y || !m) return ym;
  return new Date(Date.UTC(y, m - 1, 1)).toLocaleDateString("en-GB", { month: "short", year: "2-digit", timeZone: "UTC" });
}

/** The label under a bar: "5 Dec" for a day or the Monday of a week, "Dec 26" for a month. */
export function formatPeriod(iso: string, g: "day" | "week" | "month"): string {
  if (g === "month") return formatMonth(iso.slice(0, 7));
  const [y, m, d] = iso.split("-").map(Number);
  if (!y || !m || !d) return iso;
  return new Date(Date.UTC(y, m - 1, d)).toLocaleDateString("en-GB", { day: "numeric", month: "short", timeZone: "UTC" });
}

/** The longer form used in tooltips: "05 Dec 2026", "Week of 28 Dec 2026", "Dec 26". */
export function formatPeriodLong(iso: string, g: "day" | "week" | "month"): string {
  if (g === "month") return formatMonth(iso.slice(0, 7));
  return (g === "week" ? "Week of " : "") + formatDate(iso);
}

/** `hex` mixed with white: 0 keeps the colour, 1 is white. Used to tell subcategories of one category apart. */
export function lighten(hex: string, amount: number): string {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex);
  if (!m) return hex;
  const n = parseInt(m[1], 16);
  const mix = (c: number) => Math.round(c + (255 - c) * amount);
  const out = (mix((n >> 16) & 255) << 16) | (mix((n >> 8) & 255) << 8) | mix(n & 255);
  return "#" + out.toString(16).padStart(6, "0");
}

/** A "nice" axis maximum and step for a chart whose largest value is `max`. */
export function niceScale(max: number, ticks = 4): { top: number; step: number } {
  if (!(max > 0)) return { top: 1, step: 1 / ticks };
  const raw = max / ticks;
  const pow = Math.pow(10, Math.floor(Math.log10(raw)));
  const frac = raw / pow;
  const step = (frac <= 1 ? 1 : frac <= 2 ? 2 : frac <= 2.5 ? 2.5 : frac <= 5 ? 5 : 10) * pow;
  return { top: step * Math.ceil(max / step), step };
}

/** moneyball-expenses-2026-12-01_to_2026-12-31.csv, or ...-<today>.csv when no date range is set */
export function exportFilename(f: { dateFrom?: string; dateTo?: string }, today = todayISO()): string {
  const range = f.dateFrom && f.dateTo ? `${f.dateFrom}_to_${f.dateTo}` : f.dateFrom ? `from_${f.dateFrom}` : f.dateTo ? `until_${f.dateTo}` : today;
  return `moneyball-expenses-${range}.csv`;
}
