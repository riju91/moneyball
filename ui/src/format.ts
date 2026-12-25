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
  return e;
}
