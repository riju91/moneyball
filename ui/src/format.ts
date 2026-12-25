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

const AMOUNT_RE = /^\d+(\.\d{1,2})?$/;

export interface FormValues {
  date: string; amount: string; categoryId: string; subcategoryId: string;
  /** present only when "repeat" is ticked */
  recurring?: { occurrences: string };
}

export const MAX_OCCURRENCES = 52;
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
  if (v.recurring) {
    const n = v.recurring.occurrences.trim();
    if (!/^\d+$/.test(n)) e.occurrences = "Enter a whole number";
    else if (Number(n) < MIN_OCCURRENCES || Number(n) > MAX_OCCURRENCES)
      e.occurrences = `Must be between ${MIN_OCCURRENCES} and ${MAX_OCCURRENCES}`;
  }
  return e;
}
