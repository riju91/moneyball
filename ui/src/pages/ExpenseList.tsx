import { useEffect, useState } from "react";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { api } from "../api";
import { CategoryChip, PaymentBadge } from "../components/Chips";
import { formatDate, formatRupees } from "../format";
import type { Category, ExpensePage } from "../types";

const KEYS = ["categoryId", "subcategoryId", "dateFrom", "dateTo", "page"] as const;

export default function ExpenseList() {
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const location = useLocation();
  const [data, setData] = useState<ExpensePage | null>(null);
  const [categories, setCategories] = useState<Category[]>([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);

  const f = Object.fromEntries(KEYS.map((k) => [k, params.get(k) ?? ""])) as Record<(typeof KEYS)[number], string>;
  const query = params.toString();

  useEffect(() => { api.categories().then(setCategories).catch((e) => setError(e.message)); }, []);

  useEffect(() => {
    let live = true;
    setLoading(true);
    api.listExpenses(f)
      .then((d) => { if (live) { setData(d); setError(""); } })
      .catch((e) => live && setError(e.message))
      .finally(() => live && setLoading(false));
    return () => { live = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [query]);

  const update = (patch: Partial<typeof f>) => {
    const next = new URLSearchParams(params);
    Object.entries({ page: "", ...patch }).forEach(([k, v]) => (v ? next.set(k, v) : next.delete(k)));
    setParams(next);
  };

  const subs = categories.find((c) => String(c.id) === f.categoryId)?.subcategories ?? [];
  const hasFilters = Boolean(f.categoryId || f.subcategoryId || f.dateFrom || f.dateTo);
  const page = data?.page ?? 1;
  const edit = (id: number) => navigate(`/expenses/${id}/edit`, { state: { from: location.search } });

  return (
    <>
      <section className="summary">
        <div className="card stat grad-1">
          <span>{hasFilters ? "Filtered total" : "Total spent"}</span>
          <strong>{data ? formatRupees(data.totalAmount) : "—"}</strong>
        </div>
        <div className="card stat grad-2">
          <span>Entries</span>
          <strong>{data ? data.totalItems : "—"}</strong>
        </div>
      </section>

      <section className="card filters" aria-label="Filters">
        <label>Category
          <select value={f.categoryId} onChange={(e) => update({ categoryId: e.target.value, subcategoryId: "" })}>
            <option value="">All categories</option>
            {categories.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
          </select>
        </label>
        <label>Subcategory
          <select value={f.subcategoryId} disabled={!f.categoryId} onChange={(e) => update({ subcategoryId: e.target.value })}>
            <option value="">All subcategories</option>
            {subs.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
          </select>
        </label>
        <label>From
          <input type="date" value={f.dateFrom} max={f.dateTo || undefined} onChange={(e) => update({ dateFrom: e.target.value })} />
        </label>
        <label>To
          <input type="date" value={f.dateTo} min={f.dateFrom || undefined} onChange={(e) => update({ dateTo: e.target.value })} />
        </label>
        <button className="btn ghost" disabled={!hasFilters} onClick={() => setParams(new URLSearchParams())}>Clear</button>
      </section>

      {error && <div className="alert">⚠ {error}</div>}

      <section className="card table-card">
        <table>
          <thead>
            <tr><th>Date</th><th>Category</th><th>Subcategory</th><th>Payment</th><th>Description</th><th className="num">Amount</th></tr>
          </thead>
          <tbody>
            {data?.items.map((e) => (
              <tr key={e.id} tabIndex={0} className="clickable" onClick={() => edit(e.id)}
                  onKeyDown={(ev) => ev.key === "Enter" && edit(e.id)} aria-label={`Edit expense ${e.id}`}>
                <td>{formatDate(e.date)}{e.recurringExpenseId && <span className="repeat-mark" title="Part of a recurring expense" aria-label="recurring"> 🔁</span>}</td>
                <td><CategoryChip name={e.category.name} color={e.category.color} /></td>
                <td>{e.subcategory.name}</td>
                <td><PaymentBadge method={e.paymentMethod} /></td>
                <td className="desc">{e.description || <span className="muted">—</span>}</td>
                <td className="num amount">{formatRupees(e.amount)}</td>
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
