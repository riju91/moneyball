import type { PaymentMethodRef } from "../types";

export function CategoryChip({ name, color }: { name: string; color?: string }) {
  const c = color ?? "#6366f1";
  return <span className="chip" style={{ background: c + "22", color: c, borderColor: c + "55" }}>{name}</span>;
}

const PM_COLORS: Record<string, string> = {
  UPI: "#7c3aed", CREDIT_CARD: "#db2777", DEBIT_CARD: "#0891b2", CASH: "#16a34a",
  NET_BANKING: "#2563eb", WALLET: "#ea580c", OTHER: "#64748b",
};

export function PaymentBadge({ method }: { method: PaymentMethodRef | null }) {
  if (!method) return <span className="muted" title="Payment method not specified">—</span>;
  const c = PM_COLORS[method.type] ?? "#64748b";
  return <span className="badge" style={{ background: c }}>{method.name}</span>;
}
