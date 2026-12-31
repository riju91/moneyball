import { useEffect, useState, type ReactNode } from "react";
import { Navigate, useLocation, useSearchParams } from "react-router-dom";
import { api } from "./api";
import { monthStartISO, todayISO, typeLabel } from "./format";
import type { Category, Participant, PaymentMethod } from "./types";

/** URL query keys shared by the Expenses and Analytics pages ("page" belongs to the list only). */
export const FILTER_KEYS = ["categoryType", "categoryId", "subcategoryId", "dateFrom", "dateTo", "paymentMethodId", "paidById"] as const;
export const KEYS = [...FILTER_KEYS, "page"] as const;
export type FilterValues = Record<(typeof KEYS)[number], string>;

/** The default view: the current month, from the 1st up to today. */
export const monthQuery = () => new URLSearchParams({ dateFrom: monthStartISO(), dateTo: todayISO() }).toString();

/**
 * With no filters in the URL a page defaults to the current month. Once the user clears the
 * filters the URL carries `all=1`, so "all time" survives reloads and back navigation.
 */
export function DefaultMonthGate({ children }: { children: ReactNode }) {
  const [params] = useSearchParams();
  const { pathname } = useLocation();
  if (!KEYS.some((k) => params.get(k)) && !params.get("all")) return <Navigate replace to={`${pathname}?${monthQuery()}`} />;
  return <>{children}</>;
}

/** The filter state of the current URL, plus the options the filter bar offers. */
export function useFilters() {
  const [params, setParams] = useSearchParams();
  const [categories, setCategories] = useState<Category[]>([]);
  const [methods, setMethods] = useState<PaymentMethod[]>([]);
  const [people, setPeople] = useState<Participant[]>([]);
  const [error, setError] = useState("");

  useEffect(() => {
    api.categories().then(setCategories).catch((e) => setError(e.message));
    // filter options only: failing to load them must not break the page
    api.paymentMethods().then(setMethods).catch(() => {});
    api.participants().then(setPeople).catch(() => {});
  }, []);

  const f = Object.fromEntries(KEYS.map((k) => [k, params.get(k) ?? ""])) as FilterValues;

  const update = (patch: Partial<FilterValues>) => {
    const next = new URLSearchParams(params);
    Object.entries({ page: "", ...patch }).forEach(([k, v]) => (v ? next.set(k, v) : next.delete(k)));
    if (FILTER_KEYS.some((k) => next.get(k))) next.delete("all"); else next.set("all", "1");
    setParams(next);
  };
  const hasFilters = FILTER_KEYS.some((k) => f[k]);
  const hasOtherFilters = Boolean(f.categoryType || f.categoryId || f.subcategoryId || f.paymentMethodId || f.paidById);
  const isThisMonth = f.dateFrom === monthStartISO() && f.dateTo === todayISO();
  return { params, setParams, f, update, categories, methods, people, error, hasFilters, hasOtherFilters, isThisMonth };
}
export type Filters = ReturnType<typeof useFilters>;

/** The filter card shared by the Expenses and Analytics pages. */
export function FilterBar({ filters }: { filters: Filters }) {
  const { f, update, categories, methods, people, setParams, hasFilters, hasOtherFilters, isThisMonth } = filters;
  const [open, setOpen] = useState(false); // phones only: the filter form is collapsible

  const visibleCategories = f.categoryType ? categories.filter((c) => c.type === f.categoryType) : categories;
  const subs = categories.find((c) => String(c.id) === f.categoryId)?.subcategories ?? [];
  const onTypeChange = (type: string) => {
    const keep = categories.find((c) => String(c.id) === f.categoryId)?.type === type;
    update(keep || !type ? { categoryType: type } : { categoryType: type, categoryId: "", subcategoryId: "" });
  };
  // the date range counts as one filter in the badge on the phone's "Filters" button
  const active = (f.dateFrom || f.dateTo ? 1 : 0) + [f.categoryType, f.categoryId, f.subcategoryId, f.paymentMethodId, f.paidById].filter(Boolean).length;

  return (
    <section className="card filters" aria-label="Filters">
      <button type="button" className="filters-toggle" aria-expanded={open} aria-controls="filters-body" onClick={() => setOpen((o) => !o)}>
        <span>Filters</span>
        {active > 0 && <span className="count" aria-label={`${active} active`}>{active}</span>}
        <span className="chev" aria-hidden="true">{open ? "▴" : "▾"}</span>
      </button>
      <div id="filters-body" className={"filters-body" + (open ? " open" : "")}>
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
          <button className="btn ghost" disabled={isThisMonth && !hasOtherFilters} onClick={() => setParams(new URLSearchParams(monthQuery()))}>This month</button>
          <button className="btn ghost" disabled={!hasFilters} onClick={() => setParams(new URLSearchParams({ all: "1" }))}>Clear</button>
        </div>
      </div>
    </section>
  );
}
