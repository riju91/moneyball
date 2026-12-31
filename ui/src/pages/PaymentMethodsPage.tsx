import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { useToast } from "../components/Toast";
import { formatDate, isCardType, isExpired, paymentLabel, validatePaymentMethod } from "../format";
import type { Participant, PaymentMethod, PaymentMethodPayload, PaymentMethodType } from "../types";

const TYPES: PaymentMethodType[] = ["UPI", "CASH", "NET_BANKING", "CREDIT_CARD", "DEBIT_CARD", "WALLET", "OTHER"];
const TYPE_COLORS: Record<string, string> = {
  UPI: "#7c3aed", CREDIT_CARD: "#db2777", DEBIT_CARD: "#0891b2", CASH: "#16a34a",
  NET_BANKING: "#2563eb", WALLET: "#ea580c", OTHER: "#64748b",
};

function errText(e: unknown, what: string): string {
  if (e instanceof ApiError) {
    const first = Object.values(e.fields)[0];
    return `${what}: ${first ?? e.message}`;
  }
  return `${what}: ${(e as Error).message}`;
}

type Run = (fn: () => Promise<unknown>, ok: string, what: string) => Promise<boolean>;

export default function PaymentMethodsPage() {
  const toast = useToast();
  const [methods, setMethods] = useState<PaymentMethod[]>([]);
  const [people, setPeople] = useState<Participant[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      const [m, p] = await Promise.all([api.paymentMethods(), api.participants()]);
      setMethods(m); setPeople(p); setError("");
    } catch (e) { setError((e as Error).message); }
    finally { setLoading(false); }
  }, []);
  useEffect(() => { void load(); }, [load]);

  const run: Run = async (fn, ok, what) => {
    try { await fn(); toast("success", ok); await load(); return true; }
    catch (e) { toast("error", errText(e, what)); return false; }
  };

  return (
    <>
      <div className="page-head"><h1>Payment methods</h1></div>
      <MethodForm people={people} submitLabel="Add payment method" title="New payment method"
        onSubmit={(p) => run(() => api.createPaymentMethod(p), "Payment method added", "Could not add payment method")} resetOnSuccess />

      {error && <div className="alert">⚠ {error}</div>}
      {loading && <p className="empty">Loading…</p>}
      {!loading && methods.length === 0 && !error && <p className="empty">No payment methods yet.</p>}
      {methods.map((m) => <MethodCard key={m.id} method={m} people={people} run={run} />)}
    </>
  );
}

function toPayload(m: PaymentMethod): PaymentMethodPayload {
  return {
    type: m.type, bankName: m.bankName, last4: m.last4, nickname: m.nickname,
    belongsToId: m.belongsTo?.id ?? null, expiryDate: m.expiryDate, isActive: m.isActive,
  };
}

function MethodCard({ method: m, people, run }: { method: PaymentMethod; people: Participant[]; run: Run }) {
  const [editing, setEditing] = useState(false);
  const meta = [
    m.belongsTo ? `Belongs to ${m.belongsTo.name}` : "Shared",
    m.expiryDate ? `Expires ${formatDate(m.expiryDate)}` : "",
  ].filter(Boolean).join(" · ");

  if (editing) {
    return (
      <MethodForm initial={m} people={people} submitLabel="Save changes" title={`Edit ${m.name}`}
        onCancel={() => setEditing(false)}
        onSubmit={async (p) => {
          const ok = await run(() => api.updatePaymentMethod(m.id, p), "Payment method updated", "Could not update payment method");
          if (ok) setEditing(false);
          return ok;
        }} />
    );
  }
  return (
    <section className={"card pm-card" + (m.isActive ? "" : " inactive")} style={{ ["--c" as string]: TYPE_COLORS[m.type] }} aria-label={`Payment method ${m.name}`}>
      <div className="pm-main">
        <strong>
          {m.name}
          {!m.isActive && <span className="flag">Inactive</span>}
          {isExpired(m.expiryDate) && <span className="flag warn">Expired</span>}
        </strong>
        <span className="pm-meta">{paymentLabel(m.type)}{m.nickname && m.bankName ? ` · ${m.bankName}` : ""} · {meta}</span>
      </div>
      <button className="link-btn" onClick={() => setEditing(true)} aria-label={`Edit ${m.name}`}>Edit</button>
      <button className="link-btn" aria-label={`${m.isActive ? "Deactivate" : "Activate"} ${m.name}`}
        onClick={() => run(() => api.updatePaymentMethod(m.id, { ...toPayload(m), isActive: !m.isActive }),
          m.isActive ? "Payment method deactivated" : "Payment method activated", "Could not update payment method")}>
        {m.isActive ? "Deactivate" : "Activate"}
      </button>
      <button className="link-btn del" aria-label={`Delete ${m.name}`} onClick={async () => {
        if (!window.confirm(`Delete payment method "${m.name}"?`)) return;
        await run(() => api.deletePaymentMethod(m.id), "Payment method deleted", "Could not delete payment method");
      }}>Delete</button>
    </section>
  );
}

function MethodForm({ initial, people, title, submitLabel, onSubmit, onCancel, resetOnSuccess }: {
  initial?: PaymentMethod; people: Participant[]; title: string; submitLabel: string;
  onSubmit: (p: PaymentMethodPayload) => Promise<boolean>; onCancel?: () => void; resetOnSuccess?: boolean;
}) {
  const blank = { type: "UPI" as PaymentMethodType, bankName: "", last4: "", nickname: "", belongsToId: "", expiryDate: "", isActive: true };
  const start = initial
    ? { type: initial.type, bankName: initial.bankName, last4: initial.last4, nickname: initial.nickname,
        belongsToId: initial.belongsTo ? String(initial.belongsTo.id) : "", expiryDate: initial.expiryDate ?? "", isActive: initial.isActive }
    : blank;
  const [v, setV] = useState(start);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [saving, setSaving] = useState(false);
  const card = isCardType(v.type);
  const set = <K extends keyof typeof v>(k: K, val: (typeof v)[K]) => setV((p) => ({ ...p, [k]: val }));

  async function submit(ev: React.FormEvent) {
    ev.preventDefault();
    const errs = validatePaymentMethod(v);
    setErrors(errs);
    if (Object.keys(errs).length) return;
    setSaving(true);
    const ok = await onSubmit({
      type: v.type, bankName: v.bankName.trim(), last4: card ? v.last4.trim() : "", nickname: v.nickname.trim(),
      belongsToId: v.belongsToId ? Number(v.belongsToId) : null, expiryDate: v.expiryDate || null, isActive: v.isActive,
    });
    setSaving(false);
    if (ok && resetOnSuccess) setV(blank);
  }

  return (
    <form className="card pm-form" onSubmit={submit} noValidate aria-label={title}>
      <h2>{title}</h2>
      <Field label="Type" error={errors.type}>
        <select value={v.type} onChange={(e) => set("type", e.target.value as PaymentMethodType)}>
          {TYPES.map((t) => <option key={t} value={t}>{paymentLabel(t)}</option>)}
        </select>
      </Field>
      <Field label={card ? "Bank name *" : "Bank name"} error={errors.bankName}>
        <input type="text" value={v.bankName} maxLength={100} placeholder="e.g. HDFC Bank" onChange={(e) => set("bankName", e.target.value)} />
      </Field>
      {card && (
        <Field label="Last 4 digits" error={errors.last4}>
          <input type="text" inputMode="numeric" value={v.last4} maxLength={4} placeholder="Optional, e.g. 1234"
            onChange={(e) => set("last4", e.target.value.replace(/\D/g, ""))} />
        </Field>
      )}
      <Field label="Nickname" error={errors.nickname}>
        <input type="text" value={v.nickname} maxLength={100} placeholder="Optional" onChange={(e) => set("nickname", e.target.value)} />
      </Field>
      <Field label="Belongs to" error={errors.belongsToId}>
        <select value={v.belongsToId} onChange={(e) => set("belongsToId", e.target.value)}>
          <option value="">Shared / nobody</option>
          {people.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
        </select>
      </Field>
      <Field label="Expiry date" error={errors.expiryDate}>
        <input type="date" value={v.expiryDate} onChange={(e) => set("expiryDate", e.target.value)} />
      </Field>
      <div className="wide">
        <label className="check">
          <input type="checkbox" checked={v.isActive} onChange={(e) => set("isActive", e.target.checked)} />
          <span>Active</span>
        </label>
        <span style={{ flex: 1 }} />
        {onCancel && <button type="button" className="btn ghost" onClick={onCancel}>Cancel</button>}
        <button className="btn primary" disabled={saving}>{saving ? "Saving…" : submitLabel}</button>
      </div>
    </form>
  );
}

function Field({ label, error, children }: { label: string; error?: string; children: React.ReactNode }) {
  return (
    <label className={"field" + (error ? " invalid" : "")}>
      <span>{label}</span>
      {children}
      {error && <small className="err" role="alert">{error}</small>}
    </label>
  );
}
