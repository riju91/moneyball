import { useEffect, useState, type FormEvent } from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router-dom";
import { api, ApiError } from "../api";
import { useToast } from "../components/Toast";
import { paymentLabel, todayISO, validateExpense } from "../format";
import type { Category } from "../types";

export default function ExpenseFormPage() {
  const { id } = useParams();
  const editing = Boolean(id);
  const navigate = useNavigate();
  const location = useLocation();
  const toast = useToast();
  const back = "/" + ((location.state as { from?: string } | null)?.from ?? "");

  const [categories, setCategories] = useState<Category[]>([]);
  const [methods, setMethods] = useState<string[]>([]);
  const [date, setDate] = useState(todayISO());
  const [amount, setAmount] = useState("");
  const [paymentMethod, setPaymentMethod] = useState("");
  const [categoryId, setCategoryId] = useState("");
  const [subcategoryId, setSubcategoryId] = useState("");
  const [description, setDescription] = useState("");
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(editing);
  const [saving, setSaving] = useState(false);
  const [loadError, setLoadError] = useState("");

  useEffect(() => {
    Promise.all([api.categories(), api.paymentMethods(), id ? api.getExpense(id) : Promise.resolve(null)])
      .then(([cats, pms, exp]) => {
        setCategories(cats);
        setMethods(pms);
        if (exp) {
          setDate(exp.date);
          setAmount(exp.amount.toFixed(2));
          setPaymentMethod(exp.paymentMethod ?? "");
          setCategoryId(String(exp.category.id));
          setSubcategoryId(String(exp.subcategory.id));
          setDescription(exp.description);
        }
      })
      .catch((e: Error) => setLoadError(e instanceof ApiError && e.status === 404 ? "This expense no longer exists." : e.message))
      .finally(() => setLoading(false));
  }, [id]);

  const subs = categories.find((c) => String(c.id) === categoryId)?.subcategories ?? [];

  async function onSubmit(ev: FormEvent) {
    ev.preventDefault();
    const v = validateExpense({ date, amount, categoryId, subcategoryId });
    setErrors(v);
    if (Object.keys(v).length) return;
    setSaving(true);
    const payload = {
      date, amount: amount.trim(), paymentMethod: paymentMethod || null,
      categoryId: Number(categoryId), subcategoryId: Number(subcategoryId), description: description.trim(),
    };
    try {
      if (id) await api.updateExpense(id, payload); else await api.createExpense(payload);
      toast("success", editing ? "Expense updated" : "Expense added");
      navigate(back);
    } catch (e) {
      if (e instanceof ApiError && Object.keys(e.fields).length) setErrors(e.fields);
      else toast("error", (e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  async function onDelete() {
    if (!id || !window.confirm("Delete this expense? This cannot be undone.")) return;
    try {
      await api.deleteExpense(id);
      toast("success", "Expense deleted");
      navigate(back);
    } catch (e) {
      toast("error", (e as Error).message);
    }
  }

  if (loading) return <p className="empty">Loading…</p>;
  if (loadError) return <div className="alert">⚠ {loadError} <Link to="/">Back to expenses</Link></div>;

  return (
    <form className="card form" onSubmit={onSubmit} noValidate>
      <h1>{editing ? "Edit expense" : "Add expense"}</h1>

      <div className="grid">
        <Field label="Date" required error={errors.date}>
          <input type="date" value={date} onChange={(e) => setDate(e.target.value)} />
        </Field>
        <Field label="Amount (₹)" required error={errors.amount}>
          <input inputMode="decimal" placeholder="0.00" value={amount} onChange={(e) => setAmount(e.target.value)} />
        </Field>
        <Field label="Category" required error={errors.categoryId}>
          <select value={categoryId} onChange={(e) => { setCategoryId(e.target.value); setSubcategoryId(""); }}>
            <option value="">Select category</option>
            {categories.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
          </select>
        </Field>
        <Field label="Subcategory" required error={errors.subcategoryId}>
          <select value={subcategoryId} disabled={!categoryId} onChange={(e) => setSubcategoryId(e.target.value)}>
            <option value="">{categoryId ? "Select subcategory" : "Choose a category first"}</option>
            {subs.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
          </select>
        </Field>
        <Field label="Payment method" error={errors.paymentMethod}>
          <select value={paymentMethod} onChange={(e) => setPaymentMethod(e.target.value)}>
            <option value="">Not specified</option>
            {methods.map((m) => <option key={m} value={m}>{paymentLabel(m)}</option>)}
          </select>
        </Field>
        <Field label="Description" error={errors.description}>
          <input maxLength={500} placeholder="Optional note" value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>
      </div>

      <div className="actions">
        {editing && <button type="button" className="btn danger" onClick={onDelete}>Delete</button>}
        <span className="spacer" />
        <Link className="btn ghost" to={back}>Cancel</Link>
        <button className="btn primary" disabled={saving}>{saving ? "Saving…" : editing ? "Save changes" : "Add expense"}</button>
      </div>
    </form>
  );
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
