import { useEffect, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { api } from "../api";
import { CategoryChip, PaymentBadge } from "../components/Chips";
import { DefaultMonthGate, FilterBar, useFilters } from "../filters";
import { formatDate, signedAmount, typeLabel } from "../format";
import type { ExpensePage } from "../types";

/** The filtered, paginated list of entries. Defaults to the current month (see DefaultMonthGate). */
export default function ExpenseList() {
  return <DefaultMonthGate><ExpenseListView /></DefaultMonthGate>;
}

function ExpenseListView() {
  const navigate = useNavigate();
  const location = useLocation();
  const filters = useFilters();
  const { f, params, update, hasFilters } = filters;
  const [data, setData] = useState<ExpensePage | null>(null);
  const [fetchError, setFetchError] = useState("");
  const [loading, setLoading] = useState(true);
  const error = fetchError || filters.error;
  const query = params.toString();

  useEffect(() => {
    let live = true;
    setLoading(true);
    api.listExpenses(f)
      .then((d) => { if (live) { setData(d); setFetchError(""); } })
      .catch((e) => live && setFetchError(e.message))
      .finally(() => live && setLoading(false));
    return () => { live = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [query]);

  const page = data?.page ?? 1;
  const edit = (id: number) => navigate(`/expenses/${id}/edit`, { state: { from: location.search } });

  return (
    <>
      <FilterBar filters={filters} />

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

      {data && data.totalItems > 0 && <p className="result-count muted">{data.totalItems} {data.totalItems === 1 ? "entry" : "entries"}</p>}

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
