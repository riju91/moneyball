import { useEffect, useState } from "react";
import { api } from "../api";
import { BarList, DonutChart, MonthlyChart } from "../components/Charts";
import SpendOverTime from "../components/SpendOverTime";
import TotalsPanel from "../components/TotalsPanel";
import { DefaultMonthGate, FilterBar, useFilters } from "../filters";
import { todayISO } from "../format";
import type { Analytics, Granularity, Summary } from "../types";

const NOUN: Record<string, string> = { EXPENSE: "Spending", INCOME: "Income", INVESTMENT: "Investments" };

/** Savings totals and charts for the same filters as the Expenses page. */
export default function AnalyticsPage() {
  return <DefaultMonthGate><AnalyticsView /></DefaultMonthGate>;
}

function AnalyticsView() {
  const filters = useFilters();
  const { f, params, hasFilters, hasOtherFilters, isThisMonth } = filters;
  const [summary, setSummary] = useState<Summary | null>(null);
  const [data, setData] = useState<Analytics | null>(null);
  const [fetchError, setFetchError] = useState("");
  const [loading, setLoading] = useState(true);
  const query = params.toString();
  // daily by default, since the default filter is the current month; kept in the URL like the filters
  const g = params.get("granularity");
  const granularity: Granularity = g === "week" || g === "month" ? g : "day";
  const setGranularity = (next: Granularity) => {
    const p = new URLSearchParams(params);
    if (next === "day") p.delete("granularity"); else p.set("granularity", next);
    filters.setParams(p);
  };

  useEffect(() => {
    let live = true;
    setLoading(true);
    api.analytics(f)
      .then((a) => { if (live) { setData(a); setFetchError(""); } })
      .catch((e) => live && setFetchError(e.message))
      .finally(() => live && setLoading(false));
    api.summary(f, todayISO()).then((sm) => live && setSummary(sm)).catch(() => {});
    return () => { live = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [query]);

  const error = fetchError || filters.error;
  const noun = NOUN[data?.breakdownType ?? "EXPENSE"];
  const empty = data && data.byCategory.length === 0 && data.monthly.length === 0;
  const entries = data?.byCategory.reduce((n, c) => n + c.count, 0);

  return (
    <>
      <section className="summary" aria-label="Totals">
        <TotalsPanel testId="panel-ytd" accent="grad-1" title="Year to date" subtitle={String(new Date().getFullYear())} totals={summary?.ytd} />
        <TotalsPanel testId="panel-month" accent="grad-3" title="This month"
          subtitle={new Date().toLocaleDateString("en-GB", { month: "long", year: "numeric" })} totals={summary?.month} />
        <TotalsPanel testId="panel-filtered" accent="grad-2" title="Current filters"
          subtitle={!hasFilters ? "All time" : isThisMonth && !hasOtherFilters ? "This month so far" : "Filtered"} totals={summary?.filtered} />
      </section>

      <FilterBar filters={filters} />

      {error && <div className="alert">⚠ {error}</div>}
      {loading && !data && <p className="empty">Loading…</p>}
      {empty && <p className="empty">Nothing to chart for these filters.</p>}

      {data && !empty && (
        <div className="charts">
          <section className="card chart-card trend" aria-label="Monthly trend">
            <h2>Monthly trend</h2>
            <MonthlyChart data={data.monthly} />
          </section>

          {data.byCategory.length > 0 ? (
            <>
              <section className="card chart-card share" aria-label={`${noun} by category`}>
                <h2>{noun} by category{entries !== undefined && <small className="muted"> · {entries} {entries === 1 ? "entry" : "entries"}</small>}</h2>
                <DonutChart items={data.byCategory} label={`${noun} by category`} />
              </section>
              <section className="card chart-card" aria-label={`${noun} by payment method`}>
                <h2>{noun} by payment method</h2>
                <BarList items={data.byPaymentMethod} label={`${noun} by payment method`} />
              </section>
              <section className="card chart-card" aria-label={`${noun} by payer`}>
                <h2>{noun} by who paid</h2>
                <BarList items={data.byPaidBy} label={`${noun} by who paid`} />
              </section>
            </>
          ) : (
            <p className="empty wide">No {noun.toLowerCase()} entries for these filters.</p>
          )}
        </div>
      )}

      <SpendOverTime filters={f} granularity={granularity} onGranularity={setGranularity} />
    </>
  );
}
