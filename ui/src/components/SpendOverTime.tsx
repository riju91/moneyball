import { useEffect, useState } from "react";
import { api } from "../api";
import { lighten, formatRupees } from "../format";
import type { FilterValues } from "../filters";
import type { Granularity, SeriesNode, SpendSeries } from "../types";
import { StackedBarChart, type Stack } from "./Charts";

export const GRANULARITIES: { value: Granularity; label: string; unit: string; noun: string }[] = [
  { value: "day", label: "Daily", unit: "days", noun: "day" },
  { value: "week", label: "Weekly", unit: "weeks", noun: "week" },
  { value: "month", label: "Monthly", unit: "months", noun: "month" },
];
const NOUN: Record<string, string> = { EXPENSE: "Spending", INCOME: "Income", INVESTMENT: "Investments" };
const FALLBACK = "#6366f1";

/** The blocks of one category's bar: its subcategories, as shades of the category's colour. */
function stacksOf(c: SeriesNode): Stack[] {
  const subs = c.subcategories ?? [];
  if (subs.length === 0) return [{ key: String(c.id), name: c.name, color: c.color || FALLBACK, values: c.series }];
  return subs.map((s, i) => ({
    key: String(s.id),
    name: s.name,
    color: lighten(c.color || FALLBACK, subs.length === 1 ? 0 : Math.min(0.6, (i / (subs.length - 1)) * 0.6)),
    values: s.series,
  }));
}

/**
 * Spend over time: one chart per category, with its subcategories stacked inside, at daily,
 * weekly or monthly level. It follows the page's filters.
 */
export default function SpendOverTime({ filters, granularity, onGranularity }: {
  filters: FilterValues; granularity: Granularity; onGranularity: (g: Granularity) => void;
}) {
  const [data, setData] = useState<SpendSeries | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const key = JSON.stringify(filters) + granularity;

  useEffect(() => {
    let live = true;
    setLoading(true);
    api.spendSeries(filters, granularity)
      .then((s) => { if (live) { setData(s); setError(""); } })
      .catch((e) => live && setError(e.message))
      .finally(() => live && setLoading(false));
    return () => { live = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);

  const current = GRANULARITIES.find((g) => g.value === granularity)!;
  const noun = NOUN[data?.breakdownType ?? "EXPENSE"];

  return (
    <section className="spend" aria-label="Spend over time">
      <div className="spend-head">
        <h2>{noun} over time</h2>
        <div className="seg" role="group" aria-label="Period">
          {GRANULARITIES.map((g) => (
            <button key={g.value} type="button" aria-pressed={g.value === granularity} className={g.value === granularity ? "on" : ""} onClick={() => onGranularity(g.value)}>
              {g.label}
            </button>
          ))}
        </div>
      </div>
      {error && <div className="alert">⚠ {error}</div>}
      {data?.truncated && (
        <p className="muted spend-note">Showing the latest {data.periods.length} {current.unit}. Narrow the date range to see earlier ones.</p>
      )}
      {loading && !data && <p className="empty">Loading…</p>}
      {data && data.categories.length === 0 && !error && <p className="empty">No {noun.toLowerCase()} entries for these filters.</p>}
      {data && data.categories.length > 0 && (
        <div className="spend-grid">
          {data.categories.map((c) => {
            const stacks = stacksOf(c);
            return (
              <section key={c.id} className="card chart-card spend-card" aria-label={`${c.name} by ${current.noun}`}>
                <h3>
                  <span className="dot" style={{ background: c.color || FALLBACK }} aria-hidden="true" />
                  <span className="name">{c.name}</span>
                  <strong>{formatRupees(c.total)}</strong>
                </h3>
                <StackedBarChart periods={data.periods} stacks={stacks} granularity={data.granularity}
                  label={`${c.name} ${noun.toLowerCase()} by ${current.noun}`} testId={`chart-series-${c.id}`} />
                {stacks.length > 1 && (
                  <ul className="legend-list sub-legend" aria-label={`${c.name} subcategories`}>
                    {stacks.map((st, i) => (
                      <li key={st.key}>
                        <i style={{ background: st.color }} />
                        <span className="name">{st.name}</span>
                        <span className="amt">{formatRupees(c.subcategories![i].total)}</span>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
            );
          })}
        </div>
      )}
    </section>
  );
}
