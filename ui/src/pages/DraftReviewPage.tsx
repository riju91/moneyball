import { useEffect, useState, type FormEvent } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { api, ApiError } from "../api";
import SubcategorySelect from "../components/SubcategorySelect";
import { useDraftCount } from "../components/DraftCount";
import { useToast } from "../components/Toast";
import { CATEGORY_TYPES, formatDate, typeLabel, validateExpense } from "../format";
import type { Category, CategoryType, Draft, Participant, PaymentMethod } from "../types";

/** Check one draft, fix what is missing, then add it to the expenses, save it for later, or discard it. */
export default function DraftReviewPage() {
  const { id = "" } = useParams();
  const navigate = useNavigate();
  const toast = useToast();
  const { refresh } = useDraftCount();

  const [draft, setDraft] = useState<Draft | null>(null);
  const [categories, setCategories] = useState<Category[]>([]);
  const [methods, setMethods] = useState<PaymentMethod[]>([]);
  const [people, setPeople] = useState<Participant[]>([]);
  const [date, setDate] = useState("");
  const [amount, setAmount] = useState("");
  const [categoryType, setCategoryType] = useState<CategoryType>("EXPENSE");
  const [categoryId, setCategoryId] = useState("");
  const [subcategoryId, setSubcategoryId] = useState("");
  const [paymentMethodId, setPaymentMethodId] = useState("");
  const [paidById, setPaidById] = useState("");
  const [description, setDescription] = useState("");
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    Promise.all([api.getDraft(id), api.categories(), api.paymentMethods(), api.participants()])
      .then(([d, cats, pms, ppl]) => {
        setDraft(d);
        setCategories(cats);
        setMethods(pms);
        setPeople(ppl);
        setDate(d.date);
        setAmount(d.amount.toFixed(2));
        setCategoryType(d.category?.type === "INCOME" || d.category?.type === "INVESTMENT" ? d.category.type : "EXPENSE");
        setCategoryId(d.category ? String(d.category.id) : "");
        setSubcategoryId(d.subcategory ? String(d.subcategory.id) : "");
        setPaymentMethodId(d.paymentMethod ? String(d.paymentMethod.id) : "");
        setPaidById(d.paidBy ? String(d.paidBy.id) : "");
        setDescription(d.description);
      })
      .catch((e: Error) => setLoadError(e instanceof ApiError && e.status === 404
        ? "This draft was already added, discarded or removed." : e.message))
      .finally(() => setLoading(false));
  }, [id]);

  const typedCategories = categories.filter((c) => (c.type ?? "EXPENSE") === categoryType);
  const onTypeChange = (t: CategoryType) => {
    setCategoryType(t);
    const current = categories.find((c) => String(c.id) === categoryId);
    if (current && (current.type ?? "EXPENSE") !== t) { setCategoryId(""); setSubcategoryId(""); }
  };
  // inactive methods cannot be chosen, but one the draft already has stays visible
  const selectable = methods.filter((m) => m.isActive || String(m.id) === paymentMethodId);

  const payload = () => ({
    date, amount: amount.trim(),
    categoryId: categoryId ? Number(categoryId) : null,
    subcategoryId: subcategoryId ? Number(subcategoryId) : null,
    paymentMethodId: paymentMethodId ? Number(paymentMethodId) : null,
    paidById: paidById ? Number(paidById) : null,
    description: description.trim(),
  });

  /** Saving a draft only needs a date and an amount; approving also needs a category and subcategory. */
  function check(forApproval: boolean): boolean {
    const v = validateExpense({ date, amount, categoryId, subcategoryId });
    if (!forApproval) { delete v.categoryId; delete v.subcategoryId; }
    setErrors(v);
    return Object.keys(v).length === 0;
  }

  async function save(): Promise<boolean> {
    try { setDraft(await api.updateDraft(id, payload())); return true; }
    catch (e) {
      if (e instanceof ApiError && Object.keys(e.fields).length) setErrors(e.fields);
      else toast("error", (e as Error).message);
      return false;
    }
  }

  async function onSave(ev: FormEvent) {
    ev.preventDefault();
    if (!check(false)) return;
    setBusy(true);
    if (await save()) toast("success", "Draft saved");
    setBusy(false);
  }

  async function onApprove() {
    if (!check(true)) return;
    setBusy(true);
    try {
      if (await save()) {
        await api.approveDraft(id);
        toast("success", "Added to your expenses");
        refresh();
        navigate("/drafts");
        return;
      }
    } catch (e) {
      if (e instanceof ApiError && Object.keys(e.fields).length) setErrors(e.fields);
      else toast("error", (e as Error).message);
    }
    setBusy(false);
  }

  async function onDiscard() {
    if (!window.confirm("Discard this draft? It will not be added to your expenses.")) return;
    setBusy(true);
    try {
      await api.discardDraft(id);
      toast("success", "Draft discarded");
      refresh();
      navigate("/drafts");
    } catch (e) {
      toast("error", (e as Error).message);
      setBusy(false);
    }
  }

  if (loading) return <p className="empty">Loading…</p>;
  if (loadError) return <div className="alert">⚠ {loadError} <Link to="/drafts">Back to drafts</Link></div>;
  const hints = draft?.hints ?? {};

  return (
    <form className="card form" onSubmit={onSave} noValidate>
      <h1>Review draft</h1>
      <p className="muted draft-from">
        Sent by <strong>{draft?.source || "another app"}</strong>
        {draft?.createdAt && <> on {formatDate(draft.createdAt.slice(0, 10))}</>}. Nothing is in your expenses until you add it.
      </p>

      <div className="grid">
        <Field label="Date" required error={errors.date}>
          <input type="date" value={date} onChange={(e) => setDate(e.target.value)} />
        </Field>
        <Field label="Amount (₹)" required error={errors.amount}>
          <input inputMode="decimal" placeholder="0.00" value={amount} onChange={(e) => setAmount(e.target.value)} />
        </Field>
        <Field label="Category type">
          <select value={categoryType} onChange={(e) => onTypeChange(e.target.value as CategoryType)}>
            {CATEGORY_TYPES.map((t) => <option key={t} value={t}>{typeLabel(t)}</option>)}
          </select>
        </Field>
        <Field label="Category" required error={errors.categoryId}>
          <select value={categoryId} onChange={(e) => { setCategoryId(e.target.value); setSubcategoryId(""); }}>
            <option value="">Select category</option>
            {typedCategories.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
          </select>
          {hints.category && !categoryId && <Hint>The sending app called it “{hints.category}”</Hint>}
        </Field>
        <Field label="Subcategory" required error={errors.subcategoryId}>
          <SubcategorySelect category={categories.find((c) => String(c.id) === categoryId)}
            value={subcategoryId} onChange={setSubcategoryId} onCreated={async () => setCategories(await api.categories())} />
          {hints.subcategory && !subcategoryId && <Hint>The sending app called it “{hints.subcategory}”</Hint>}
        </Field>
        <Field label="Payment method" error={errors.paymentMethodId}>
          <select value={paymentMethodId} onChange={(e) => setPaymentMethodId(e.target.value)}>
            <option value="">Not specified</option>
            {selectable.map((m) => (
              <option key={m.id} value={m.id}>{m.name}{m.belongsTo ? ` — ${m.belongsTo.name}` : ""}{m.isActive ? "" : " (inactive)"}</option>
            ))}
          </select>
          {hints.paymentMethod && !paymentMethodId && <Hint>The sending app called it “{hints.paymentMethod}”</Hint>}
        </Field>
        <Field label="Paid by" error={errors.paidById}>
          <select value={paidById} onChange={(e) => setPaidById(e.target.value)}>
            <option value="">Not specified</option>
            {people.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
          {hints.paidBy && !paidById && <Hint>The sending app called them “{hints.paidBy}”</Hint>}
        </Field>
        <Field label="Description" error={errors.description}>
          <input maxLength={500} placeholder="Optional note" value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>
      </div>

      <div className="actions">
        <button type="button" className="btn danger" disabled={busy} onClick={onDiscard}>Discard</button>
        <span className="spacer" />
        <Link className="btn ghost" to="/drafts">Cancel</Link>
        <button className="btn ghost" disabled={busy}>Save draft</button>
        <button type="button" className="btn primary" disabled={busy} onClick={onApprove}>Add to expenses</button>
      </div>
    </form>
  );
}

function Hint({ children }: { children: React.ReactNode }) {
  return <small className="muted hint">{children}</small>;
}

function Field({ label, required, error, children }: { label: string; required?: boolean; error?: string; children: React.ReactNode }) {
  return (
    <label className={"field" + (error ? " invalid" : "")}>
      <span>{label}{required && <b className="req"> *</b>}</span>
      {children}
      {error && <small className="err" role="alert">{error}</small>}
    </label>
  );
}
