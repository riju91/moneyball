import { useEffect, useState, type FormEvent } from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router-dom";
import { api, ApiError } from "../api";
import { useToast } from "../components/Toast";
import SubcategorySelect from "../components/SubcategorySelect";
import SeriesLength from "../components/SeriesLength";
import { CATEGORY_TYPES, formatDate, resolveLength, todayISO, typeLabel, validateExpense, type LengthInput } from "../format";
import type { Category, CategoryType, Frequency, Participant, PaymentMethod, Recurring } from "../types";

export default function ExpenseFormPage() {
  const { id } = useParams();
  const editing = Boolean(id);
  const navigate = useNavigate();
  const location = useLocation();
  const toast = useToast();
  const back = "/" + ((location.state as { from?: string } | null)?.from ?? "");

  const [categories, setCategories] = useState<Category[]>([]);
  const [methods, setMethods] = useState<PaymentMethod[]>([]);
  const [people, setPeople] = useState<Participant[]>([]);
  const [date, setDate] = useState(todayISO());
  const [amount, setAmount] = useState("");
  const [paymentMethodId, setPaymentMethodId] = useState("");
  const [paidById, setPaidById] = useState("");
  const [categoryType, setCategoryType] = useState<CategoryType>("EXPENSE"); // the category list shows only this type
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
  const [length, setLength] = useState<LengthInput>({ mode: "count", occurrences: "12", endDate: "", frequency: "MONTHLY" });
  const [seriesLength, setSeriesLength] = useState<LengthInput | null>(null);
  const [series, setSeries] = useState<Recurring | null>(null);

  // only categories of the chosen type are offered; a missing type counts as an expense
  const typedCategories = categories.filter((c) => (c.type ?? "EXPENSE") === categoryType);
  const onTypeChange = (t: CategoryType) => {
    setCategoryType(t);
    // a selected category of another type no longer applies
    const current = categories.find((c) => String(c.id) === categoryId);
    if (current && (current.type ?? "EXPENSE") !== t) { setCategoryId(""); setSubcategoryId(""); }
  };

  useEffect(() => {
    Promise.all([api.categories(), api.paymentMethods(), api.participants(), id ? api.getExpense(id) : Promise.resolve(null)])
      .then(([cats, pms, ppl, exp]) => {
        setCategories(cats);
        setMethods(pms);
        setPeople(ppl);
        if (exp) {
          setDate(exp.date);
          setAmount(exp.amount.toFixed(2));
          setPaymentMethodId(exp.paymentMethod ? String(exp.paymentMethod.id) : "");
          setPaidById(exp.paidBy ? String(exp.paidBy.id) : "");
          setCategoryType(exp.category.type ?? "EXPENSE");
          setCategoryId(String(exp.category.id));
          setSubcategoryId(String(exp.subcategory.id));
          setDescription(exp.description);
          if (exp.recurringExpenseId) api.getRecurring(exp.recurringExpenseId).then((sr) => {
            setSeries(sr);
            setSeriesLength({ mode: "count", occurrences: String(sr.occurrences), endDate: sr.endDate, frequency: sr.frequency });
          }).catch(() => {});
        }
      })
      .catch((e: Error) => setLoadError(e instanceof ApiError && e.status === 404 ? "This expense no longer exists." : e.message))
      .finally(() => setLoading(false));
  }, [id]);

  async function onSubmit(ev: FormEvent) {
    ev.preventDefault();
    const v = validateExpense({ date, amount, categoryId, subcategoryId, recurring: repeat ? { ...length, frequency } : undefined });
    setErrors(v);
    if (Object.keys(v).length) return;
    setSaving(true);
    const payload = {
      date, amount: amount.trim(), paymentMethodId: paymentMethodId ? Number(paymentMethodId) : null,
      paidById: paidById ? Number(paidById) : null,
      categoryId: Number(categoryId), subcategoryId: Number(subcategoryId), description: description.trim(),
    };
    try {
      if (id) await api.updateExpense(id, payload);
      else if (repeat) {
        await api.createRecurring({ ...payload, startDate: date, frequency, ...(length.mode === "count" ? { occurrences: Number(length.occurrences) } : { endDate: length.endDate }) });
      }
      else await api.createExpense(payload);
      toast("success", editing ? "Expense updated" : repeat ? `Recurring expenses added` : "Expense added");
      navigate(back);
    } catch (e) {
      if (e instanceof ApiError && Object.keys(e.fields).length) setErrors(e.fields);
      else toast("error", (e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  const shared = () => ({
    amount: amount.trim(), paymentMethodId: paymentMethodId ? Number(paymentMethodId) : null,
    paidById: paidById ? Number(paidById) : null,
    categoryId: Number(categoryId), subcategoryId: Number(subcategoryId), description: description.trim(),
  });

  // inactive methods can't be picked for new entries, but one already on this entry stays selectable
  const selectable = methods.filter((m) => m.isActive || String(m.id) === paymentMethodId);
  function onMethodChange(value: string) {
    setPaymentMethodId(value);
    const owner = methods.find((m) => String(m.id) === value)?.belongsTo;
    if (owner && !paidById) setPaidById(String(owner.id)); // a card's owner is the likely payer
  }

  const seriesResolved = series && seriesLength ? resolveLength(series.startDate, seriesLength) : {};
  const seriesChange = series && seriesResolved.count !== undefined ? seriesResolved.count - series.occurrences : 0;

  async function onApplyToSeries() {
    if (!series || !seriesLength) return;
    const v = validateExpense({ date, amount, categoryId, subcategoryId });
    delete v.date;
    if (seriesResolved.error) v[seriesLength.mode === "count" ? "occurrences" : "endDate"] = seriesResolved.error;
    setErrors(v);
    if (Object.keys(v).length) return;
    const resizeNote = seriesChange > 0 ? ` ${seriesChange} new entries will be added.` : seriesChange < 0 ? ` ${-seriesChange} entries (the latest ones) will be removed.` : "";
    if (!window.confirm(`Apply amount, category, subcategory, payment method, paid by and description to all ${series.expenses.length} entries in this series? Individual edits to these fields will be overwritten.${resizeNote}`)) return;
    try {
      const resize = seriesChange === 0 ? {}
        : seriesLength.mode === "count" ? { occurrences: Number(seriesLength.occurrences) } : { endDate: seriesLength.endDate };
      await api.updateRecurring(series.id, { ...shared(), ...resize });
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
          {seriesLength && (
            <span className="series-length grid">
              <SeriesLength startDate={series.startDate} value={seriesLength} onChange={setSeriesLength} errors={errors} />
              {seriesChange !== 0 && <p className="preview">
                {seriesChange > 0 ? `${seriesChange} entries will be added` : `${-seriesChange} entries will be removed`} when you apply to all entries.
              </p>}
            </span>
          )}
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
          {categories.length > 0 && typedCategories.length === 0 && (
            <small className="muted">No {typeLabel(categoryType).toLowerCase()} categories yet. <Link to="/categories">Add one</Link></small>
          )}
        </Field>
        <Field label="Subcategory" required error={errors.subcategoryId}>
          <SubcategorySelect category={categories.find((c) => String(c.id) === categoryId)}
            value={subcategoryId} onChange={setSubcategoryId} onCreated={reloadCategories} />
        </Field>
        <Field label="Payment method" error={errors.paymentMethodId}>
          <select value={paymentMethodId} onChange={(e) => onMethodChange(e.target.value)}>
            <option value="">Not specified</option>
            {selectable.map((m) => (
              <option key={m.id} value={m.id}>{m.name}{m.belongsTo ? ` — ${m.belongsTo.name}` : ""}{m.isActive ? "" : " (inactive)"}</option>
            ))}
          </select>
        </Field>
        <Field label="Paid by" error={errors.paidById}>
          <select value={paidById} onChange={(e) => setPaidById(e.target.value)}>
            <option value="">Not specified</option>
            {people.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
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
                <select value={frequency} onChange={(e) => { setFrequency(e.target.value as Frequency); setLength({ ...length, frequency: e.target.value as Frequency }); }}>
                  <option value="WEEKLY">Weekly</option>
                  <option value="MONTHLY">Monthly</option>
                </select>
              </Field>
              <SeriesLength startDate={date} value={{ ...length, frequency }} onChange={(l) => setLength(l)} errors={errors} />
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
