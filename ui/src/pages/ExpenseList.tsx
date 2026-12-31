import { useEffect, useState } from "react";
import { Link, Navigate, useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { api } from "../api";
import { CategoryChip, PaymentBadge } from "../components/Chips";
import TotalsPanel from "../components/TotalsPanel";
import { formatDate, monthStartISO, signedAmount, todayISO, typeLabel } from "../format";
import type { Category, ExpensePage, Participant, PaymentMethod, Summary } from "../types";

const KEYS = ["categoryType", "categoryId", "subcategoryId", "dateFrom", "dateTo", "paymentMethodId", "paidById", "page"] as const;

const FILTER_KEYS = KEYS.filter((k) => k !== "page");

/** The default view: the current month, from the 1st up to today. */
const monthQuery = () => new URLSearchParams({ dateFrom: monthStartISO(), dateTo: todayISO() }).toString();

/**
 * With no filters in the URL the list defaults to the current month. Once the user
 * clears the filters the URL carries `all=1`, so "all time" survives reloads and back navigation.
 */
export default function ExpenseList() {
  const [params] = useSearchParams();
  if (!KEYS.some((k) => params.get(k)) && !params.get("all")) return <Navigate replace to={`/?${monthQuery()}`} />;
  return <ExpenseListView />;
}

function ExpenseListView() {
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const location = useLocation();
  const [data, setData] = useState<ExpensePage | null>(null);
  const [categories, setCategories] = useState<Category[]>([]);
  const [summary, setSummary] = useState<Summary | null>(null);
  const [methods, setMethods] = useState<PaymentMethod[]>([]);
  const [people, setPeople] = useState<Participant[]>([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [filtersOpen, setFiltersOpen] = useState(false); // phones only: the filter form is collapsible

  const f = Object.fromEntries(KEYS.map((k) => [k, params.get(k) ?? ""])) as Record<(typeof KEYS)[number], string>;
  const query = params.toString();

  useEffect(() => {
    api.categories().then(setCategories).catch((e) => setError(e.message));
    // filter options only: failing to load them must not break the list
    api.paymentMethods().then(setMethods).catch(() => {});
    api.participants().then(setPeople).catch(() => {});
  }, []);

  useEffect(() => {
    let live = true;
    setLoading(true);
    api.listExpenses(f)
      .then((d) => { if (live) { setData(d); setError(""); } })
      .catch((e) => live && setError(e.message))
      .finally(() => live && setLoading(false));
    api.summary(f, todayISO()).then((sm) => live && setSummary(sm)).catch(() => {});
    return () => { live = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [query]);

  const update = (patch: Partial<typeof f>) => {
    const next = new URLSearchParams(params);
    Object.entries({ page: "", ...patch }).forEach(([k, v]) => (v ? next.set(k, v) : next.delete(k)));
    if (FILTER_KEYS.some((k) => next.get(k))) next.delete("all"); else next.set("all", "1");
    setParams(next);
  };

  // the category list narrows to the chosen type
  const visibleCategories = f.categoryType ? categories.filter((c) => c.type === f.categoryType) : categories;
  const subs = categories.find((c) => String(c.id) === f.categoryId)?.subcategories ?? [];
  const onTypeChange = (type: string) => {
    const keep = categories.find((c) => String(c.id) === f.categoryId)?.type === type;
    update(keep || !type ? { categoryType: type } : { categoryType: type, categoryId: "", subcategoryId: "" });
  };
  const hasFilters = FILTER_KEYS.some((k) => f[k]);
  // the date range counts as one filter in the badge on the phone's "Filters" button
  const activeFilters = (f.dateFrom || f.dateTo ? 1 : 0) + [f.categoryType, f.categoryId, f.subcategoryId, f.paymentMethodId, f.paidById].filter(Boolean).length;
  const hasOtherFilters = Boolean(f.categoryType || f.categoryId || f.subcategoryId || f.paymentMethodId || f.paidById);
  const isThisMonth = f.dateFrom === monthStartISO() && f.dateTo === todayISO();
  const page = data?.page ?? 1;
  const edit = (id: number) => navigate(`/expenses/${id}/edit`, { state: { from: location.search } });

  return (
    <>
      <section className="summary" aria-label="Totals">
        <TotalsPanel testId="panel-ytd" accent="grad-1" title="Year to date" subtitle={String(new Date().getFullYear())} totals={summary?.ytd} />
        <TotalsPanel testId="panel-month" accent="grad-3" title="This month"
          subtitle={new Date().toLocaleDateString("en-GB", { month: "long", year: "numeric" })} totals={summary?.month} />
        <TotalsPanel testId="panel-filtered" accent="grad-2" title="Current filters"
          subtitle={`${!hasFilters ? "All time" : isThisMonth && !hasOtherFilters ? "This month so far" : "Filtered"}${data ? ` · ${data.totalItems} entries` : ""}`} totals={summary?.filtered} />
      </section>

      <section className="card filters" aria-label="Filters">
        <button type="button" className="filters-toggle" aria-expanded={filtersOpen} aria-controls="filters-body"
          onClick={() => setFiltersOpen((o) => !o)}>
          <span>Filters</span>
          {activeFilters > 0 && <span className="count" aria-label={`${activeFilters} active`}>{activeFilters}</span>}
          <span className="chev" aria-hidden="true">{filtersOpen ? "▴" : "▾"}</span>
        </button>
        <div id="filters-body" className={"filters-body" + (filtersOpen ? " open" : "")}>
        <label>Type
          <select value={f.categoryType} onChange={(e) => onTypeChange(e.target.value)}>
            <option value="">All types</option>
            {(["INCOME", "EXPENSE", "INVESTMENT"] as const).map((t) => <option key={t} value={t}>{typeLabel(t)}</option>)}
          </select>
        </label>
        <label>Category
          <select value={f.categoryId} onChange={(e) => update({ categoryId: e.target.value, subcategoryId: "" })}>
            <option value="">All categories</option>
            {visibleCategories.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
          </select>
        </label>
        <label>Subcategory
          <select value={f.subcategoryId} disabled={!f.categoryId} onChange={(e) => update({ subcategoryId: e.target.value })}>
            <option value="">All subcategories</option>
            {subs.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
          </select>
        </label>
        <label className="half">From
          <input type="date" value={f.dateFrom} max={f.dateTo || undefined} onChange={(e) => update({ dateFrom: e.target.value })} />
        </label>
        <label className="half">To
          <input type="date" value={f.dateTo} min={f.dateFrom || undefined} onChange={(e) => update({ dateTo: e.target.value })} />
        </label>
        <label>Payment method
          <select value={f.paymentMethodId} onChange={(e) => update({ paymentMethodId: e.target.value })}>
            <option value="">All methods</option>
            <option value="none">Not specified</option>
            {methods.map((m) => <option key={m.id} value={m.id}>{m.name}{m.isActive ? "" : " (inactive)"}</option>)}
          </select>
        </label>
        <label>Paid by
          <select value={f.paidById} onChange={(e) => update({ paidById: e.target.value })}>
            <option value="">Anyone</option>
            {people.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </label>
        <div className="filter-actions">
          <button className="btn ghost" disabled={isThisMonth && !hasOtherFilters}
            onClick={() => setParams(new URLSearchParams(monthQuery()))}>This month</button>
          <button className="btn ghost" disabled={!hasFilters} onClick={() => setParams(new URLSearchParams({ all: "1" }))}>Clear</button>
        </div>
        </div>
      </section>

      {error && <div className="alert">⚠ {error}</div>}

      <section className="card table-card">
        <table className="expense-table">
          <thead>
            <tr><th>Date</th><th>Category</th><th>Subcategory</th><th>Payment</th><th>Paid by</th><th>Description</th><th className="num">Amount</th></tr>
          </thead>
          <tbody>
            {data?.items.map((e) => (
              <tr key={e.id} tabIndex={0} className="clickable" onClick={() => edit(e.id)}
                  onKeyDown={(ev) => ev.key === "Enter" && edit(e.id)} aria-label={`Edit expense ${e.id}`}>
                <td className="c-date">{formatDate(e.date)}{e.recurringExpenseId && <span className="repeat-mark" title="Part of a recurring expense" aria-label="recurring"> 🔁</span>}</td>
                <td className="c-cat"><CategoryChip name={e.category.name} color={e.category.color} />{e.category.type && e.category.type !== "EXPENSE" && <span className={`type-tag t-${e.category.type.toLowerCase()}`}>{typeLabel(e.category.type)}</span>}</td>
                <td className="c-sub">{e.subcategory.name}</td>
                <td className={"c-pay" + (e.paymentMethod ? "" : " is-empty")}><PaymentBadge method={e.paymentMethod} /></td>
                <td className={"c-by" + (e.paidBy ? "" : " is-empty")}>{e.paidBy ? <><span className="by-label">Paid by </span>{e.paidBy.name}</> : <span className="muted" title="Not specified">—</span>}</td>
                <td className={"desc c-desc" + (e.description ? "" : " is-empty")}>{e.description || <span className="muted">—</span>}</td>
                <td className={`c-amt num amount t-${(e.category.type ?? "EXPENSE").toLowerCase()}`}>{signedAmount(e.amount, e.category.type)}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {loading && !data && <p className="empty">Loading…</p>}
        {data && data.items.length === 0 && (
          <p className="empty">
            {hasFilters ? "No expenses match these filters." : "No expenses yet."}{" "}
            <Link to="/expenses/new">Add one</Link>
          </p>
        )}
      </section>

      {data && data.totalPages > 1 && (
        <nav className="pager" aria-label="Pagination">
          <button className="btn ghost" disabled={page <= 1} onClick={() => update({ page: String(page - 1) })}>← Prev</button>
          <span>Page {page} of {data.totalPages}</span>
          <button className="btn ghost" disabled={page >= data.totalPages} onClick={() => update({ page: String(page + 1) })}>Next →</button>
        </nav>
      )}
    </>
  );
}
