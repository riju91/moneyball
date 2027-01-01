import { useCallback, useEffect, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { api } from "../api";
import { CategoryChip, PaymentBadge } from "../components/Chips";
import { useDraftCount } from "../components/DraftCount";
import { useToast } from "../components/Toast";
import { formatDate, signedAmount } from "../format";
import type { DraftPage } from "../types";

/** Expenses suggested by other apps, waiting for someone to check them. */
export default function DraftsPage() {
  const [params, setParams] = useSearchParams();
  const page = Math.max(1, Number(params.get("page")) || 1);
  const navigate = useNavigate();
  const toast = useToast();
  const { refresh } = useDraftCount();
  const [data, setData] = useState<DraftPage | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState<number | null>(null);

  const load = useCallback(async () => {
    try {
      const d = await api.drafts(page);
      // the last page can disappear once its drafts are dealt with
      if (d.items.length === 0 && d.totalPages > 0 && page > d.totalPages) {
        setParams({ page: String(d.totalPages) }, { replace: true });
        return;
      }
      setData(d);
      setError("");
    } catch (e) { setError((e as Error).message); }
  }, [page, setParams]);
  useEffect(() => { void load(); }, [load]);

  const open = (id: number) => navigate(`/drafts/${id}`);

  async function approve(id: number) {
    setBusy(id);
    try {
      await api.approveDraft(id);
      toast("success", "Added to your expenses");
      refresh();
      await load();
    } catch (e) { toast("error", (e as Error).message); }
    finally { setBusy(null); }
  }

  async function discard(id: number) {
    if (!window.confirm("Discard this draft? It will not be added to your expenses.")) return;
    setBusy(id);
    try {
      await api.discardDraft(id);
      toast("success", "Draft discarded");
      refresh();
      await load();
    } catch (e) { toast("error", (e as Error).message); }
    finally { setBusy(null); }
  }

  return (
    <>
      <div className="page-head">
        <h1>Draft expenses</h1>
        {data && <span className="muted">{data.totalItems} waiting for review</span>}
      </div>
      <p className="muted draft-intro">
        Expenses sent in by other apps. Check each one, fix anything that is missing, then add it to your expenses or discard it.
      </p>
      {error && <div className="alert">⚠ {error}</div>}

      <section className="card table-card">
        <table className="expense-table draft-table">
          <thead>
            <tr><th>Date</th><th>Category</th><th>Subcategory</th><th>Payment</th><th>Paid by</th><th>Description</th><th className="num">Amount</th><th /></tr>
          </thead>
          <tbody>
            {data?.items.map((d) => (
              <tr key={d.id} tabIndex={0} className="clickable" onClick={() => open(d.id)}
                  onKeyDown={(ev) => ev.key === "Enter" && ev.target === ev.currentTarget && open(d.id)} aria-label={`Review draft ${d.id}`}>
                <td className="c-date">{formatDate(d.date)}</td>
                <td className="c-cat">
                  {d.category ? <CategoryChip name={d.category.name} color={d.category.color} />
                    : <span className="needs" title={d.hints.category ? `The sending app called it "${d.hints.category}"` : undefined}>
                        {d.hints.category ? `“${d.hints.category}”` : "No category"}<small> · choose one</small>
                      </span>}
                </td>
                <td className={"c-sub" + (d.subcategory || d.category ? "" : " is-empty")}>
                  {d.subcategory ? d.subcategory.name
                    : <span className="needs">{d.hints.subcategory ? `“${d.hints.subcategory}”` : "No subcategory"}</span>}
                </td>
                <td className={"c-pay" + (d.paymentMethod || d.hints.paymentMethod ? "" : " is-empty")}>
                  {d.paymentMethod ? <PaymentBadge method={d.paymentMethod} />
                    : d.hints.paymentMethod ? <span className="needs">“{d.hints.paymentMethod}”</span> : <span className="muted">—</span>}
                </td>
                <td className={"c-by" + (d.paidBy || d.hints.paidBy ? "" : " is-empty")}>
                  {d.paidBy ? d.paidBy.name : d.hints.paidBy ? <span className="needs">“{d.hints.paidBy}”</span> : <span className="muted">—</span>}
                </td>
                <td className="desc c-desc">
                  <span className={"desc-text" + (d.description ? "" : " is-empty")}>{d.description || <span className="muted">—</span>}</span>
                  {d.source && <span className="source-tag" title="The app that sent this draft">{d.source}</span>}
                </td>
                <td className={`c-amt num amount t-${(d.category?.type ?? "EXPENSE").toLowerCase()}`}>{signedAmount(d.amount, d.category?.type)}</td>
                <td className="c-act" onClick={(e) => e.stopPropagation()}>
                  <button className="btn primary sm" disabled={!d.ready || busy === d.id} onClick={() => approve(d.id)}
                    title={d.ready ? "Add to your expenses" : "Choose a category and subcategory first"} aria-label={`Approve draft ${d.id}`}>Approve</button>
                  <Link className="btn ghost sm" to={`/drafts/${d.id}`} aria-label={`Edit draft ${d.id}`}>Edit</Link>
                  <button className="btn danger sm" disabled={busy === d.id} onClick={() => discard(d.id)} aria-label={`Discard draft ${d.id}`}>Discard</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {!data && !error && <p className="empty">Loading…</p>}
        {data && data.items.length === 0 && <p className="empty">Nothing to review right now. Drafts sent by other apps will show up here.</p>}
      </section>

      {data && data.totalPages > 1 && (
        <nav className="pager" aria-label="Pagination">
          <button className="btn ghost" disabled={page <= 1} onClick={() => setParams({ page: String(page - 1) })}>← Prev</button>
          <span>Page {page} of {data.totalPages}</span>
          <button className="btn ghost" disabled={page >= data.totalPages} onClick={() => setParams({ page: String(page + 1) })}>Next →</button>
        </nav>
      )}
    </>
  );
}
