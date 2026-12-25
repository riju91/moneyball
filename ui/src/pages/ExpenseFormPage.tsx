import { useEffect, useState, type FormEvent } from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router-dom";
import { api, ApiError } from "../api";
import { useToast } from "../components/Toast";
import SubcategorySelect from "../components/SubcategorySelect";
import { formatDate, MAX_OCCURRENCES, MIN_OCCURRENCES, occurrenceDates, paymentLabel, todayISO, validateExpense } from "../format";
import type { Category, Frequency, Recurring } from "../types";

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
  // recurring (add page) / series info (edit page)
  const [repeat, setRepeat] = useState(false);
  const [frequency, setFrequency] = useState<Frequency>("MONTHLY");
  const [occurrences, setOccurrences] = useState("12");
  const [series, setSeries] = useState<Recurring | null>(null);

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
          if (exp.recurringExpenseId) api.getRecurring(exp.recurringExpenseId).then(setSeries).catch(() => {});
        }
      })
      .catch((e: Error) => setLoadError(e instanceof ApiError && e.status === 404 ? "This expense no longer exists." : e.message))
      .finally(() => setLoading(false));
  }, [id]);

  async function onSubmit(ev: FormEvent) {
    ev.preventDefault();
    const v = validateExpense({ date, amount, categoryId, subcategoryId, recurring: repeat ? { occurrences } : undefined });
    setErrors(v);
    if (Object.keys(v).length) return;
    setSaving(true);
    const payload = {
      date, amount: amount.trim(), paymentMethod: paymentMethod || null,
      categoryId: Number(categoryId), subcategoryId: Number(subcategoryId), description: description.trim(),
    };
    try {
      if (id) await api.updateExpense(id, payload);
      else if (repeat) await api.createRecurring({ ...payload, startDate: date, frequency, occurrences: Number(occurrences) });
      else await api.createExpense(payload);
      toast("success", editing ? "Expense updated" : repeat ? `${occurrences} recurring expenses added` : "Expense added");
      navigate(back);
    } catch (e) {
      if (e instanceof ApiError && Object.keys(e.fields).length) setErrors(e.fields);
      else toast("error", (e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  const shared = () => ({
    amount: amount.trim(), paymentMethod: paymentMethod || null,
    categoryId: Number(categoryId), subcategoryId: Number(subcategoryId), description: description.trim(),
  });

  async function onApplyToSeries() {
    if (!series) return;
    const v = validateExpense({ date, amount, categoryId, subcategoryId });
    delete v.date;
    setErrors(v);
    if (Object.keys(v).length) return;
    if (!window.confirm(`Apply amount, category, subcategory, payment method and description to all ${series.expenses.length} entries in this series? Individual edits to these fields will be overwritten.`)) return;
    try {
      await api.updateRecurring(series.id, shared());
      toast("success", "Series updated");
      navigate(back);
    } catch (e) {
      if (e instanceof ApiError && Object.keys(e.fields).length) setErrors(e.fields);
      else toast("error", (e as Error).message);
    }
  }

  async function onDeleteSeries() {
    if (!series || !window.confirm(`Delete all ${series.expenses.length} entries of this recurring expense? This cannot be undone.`)) return;
    try {
      await api.deleteRecurring(series.id);
      toast("success", "Series deleted");
      navigate(back);
    } catch (e) {
      toast("error", (e as Error).message);
    }
  }

  async function reloadCategories() { setCategories(await api.categories()); }

  const preview = repeat && !errors.occurrences && /^\d+$/.test(occurrences)
    && Number(occurrences) >= MIN_OCCURRENCES && Number(occurrences) <= MAX_OCCURRENCES
    ? occurrenceDates(date, frequency, Number(occurrences)) : [];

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

      {series && (
        <div className="series-banner" role="note">
          <strong>🔁 Part of a {series.frequency.toLowerCase()} recurring expense</strong>
          <span>{series.expenses.length} entries, {formatDate(series.expenses[0]?.date ?? series.startDate)} → {formatDate(series.expenses[series.expenses.length - 1]?.date ?? series.startDate)}. "Save changes" only changes this entry.</span>
          <span className="series-actions">
            <button type="button" className="btn ghost sm" onClick={onApplyToSeries}>Apply form values to all entries</button>
            <button type="button" className="btn danger sm" onClick={onDeleteSeries}>Delete entire series</button>
          </span>
        </div>
      )}

      <div className="grid">
        <Field label={repeat ? "Start date" : "Date"} required error={errors.date}>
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
          <SubcategorySelect category={categories.find((c) => String(c.id) === categoryId)}
            value={subcategoryId} onChange={setSubcategoryId} onCreated={reloadCategories} />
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

      {!editing && (
        <div className="repeat">
          <label className="check">
            <input type="checkbox" checked={repeat} onChange={(e) => setRepeat(e.target.checked)} />
            <span>Repeat this expense</span>
          </label>
          {repeat && (
            <div className="grid repeat-fields">
              <Field label="Frequency" required error={errors.frequency}>
                <select value={frequency} onChange={(e) => setFrequency(e.target.value as Frequency)}>
                  <option value="WEEKLY">Weekly</option>
                  <option value="MONTHLY">Monthly</option>
                </select>
              </Field>
              <Field label={`Number of times (${MIN_OCCURRENCES}–${MAX_OCCURRENCES})`} required error={errors.occurrences}>
                <input inputMode="numeric" value={occurrences} onChange={(e) => setOccurrences(e.target.value)} />
              </Field>
              {preview.length > 0 && (
                <p className="preview">
                  Adds {preview.length} entries: {formatDate(preview[0])}, {formatDate(preview[1])}
                  {preview.length > 3 && ", …"}{preview.length > 2 && `, ${formatDate(preview[preview.length - 1])}`}
                </p>
              )}
            </div>
          )}
        </div>
      )}

      <div className="actions">
        {editing && <button type="button" className="btn danger" onClick={onDelete}>Delete</button>}
        <span className="spacer" />
        <Link className="btn ghost" to={back}>Cancel</Link>
        <button className="btn primary" disabled={saving}>{saving ? "Saving…" : editing ? "Save changes" : repeat ? "Add recurring expenses" : "Add expense"}</button>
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
