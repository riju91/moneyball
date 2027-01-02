import { compactRupees, formatMonth, formatPeriod, formatPeriodLong, formatRupees, niceScale } from "../format";
import type { BreakdownItem, Granularity, MonthTotals } from "../types";

/** Series colours: income green, expense pink/red, investment blue (matches the list). */
export const SERIES = { income: "#16a34a", expense: "#ec4899", investment: "#2563eb" } as const;
const PALETTE = ["#6366f1", "#ec4899", "#f59e0b", "#10b981", "#0ea5e9", "#8b5cf6", "#ef4444", "#14b8a6"];
const OTHER = "#94a3b8";

const pct = (part: number, total: number) => (total > 0 ? Math.round((part / total) * 1000) / 10 : 0);

/** Grouped bars per month: income, expense and investment. */
export function MonthlyChart({ data }: { data: MonthTotals[] }) {
  const W = 640, H = 260, L = 48, R = 10, T = 12, B = 34;
  const max = Math.max(0, ...data.flatMap((m) => [m.income, m.expense, m.investment]));
  const { top, step } = niceScale(max);
  const ticks: number[] = [];
  for (let v = 0; v <= top + step / 1000; v += step) ticks.push(v);
  const plotW = W - L - R, plotH = H - T - B;
  const slot = plotW / Math.max(1, data.length);
  const barW = Math.max(3, Math.min(22, (slot * 0.8) / 3));
  const y = (v: number) => T + plotH - (v / top) * plotH;
  const keys = ["income", "expense", "investment"] as const;
  const every = Math.ceil(data.length / 8); // thin the month labels when there are many
  const summary = data.map((m) => `${formatMonth(m.month)}: income ${formatRupees(m.income)}, expenses ${formatRupees(m.expense)}, investments ${formatRupees(m.investment)}`).join("; ");

  return (
    <figure className="chart" data-testid="chart-monthly">
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`Monthly income, expenses and investments. ${summary}`} preserveAspectRatio="xMidYMid meet">
        {ticks.map((v) => (
          <g key={v}>
            <line x1={L} x2={W - R} y1={y(v)} y2={y(v)} className="grid-line" />
            <text x={L - 6} y={y(v) + 4} textAnchor="end" className="axis-label">{compactRupees(v)}</text>
          </g>
        ))}
        {data.map((m, i) => {
          const x0 = L + i * slot + (slot - barW * 3) / 2;
          return (
            <g key={m.month}>
              {keys.map((k, j) => {
                const h = (m[k] / top) * plotH;
                return h > 0 ? (
                  <rect key={k} x={x0 + j * barW} y={T + plotH - h} width={barW - 1} height={h} rx={2} fill={SERIES[k]}>
                    <title>{`${formatMonth(m.month)} · ${k}: ${formatRupees(m[k])}`}</title>
                  </rect>
                ) : null;
              })}
              {i % every === 0 && <text x={L + i * slot + slot / 2} y={H - 12} textAnchor="middle" className="axis-label">{formatMonth(m.month)}</text>}
            </g>
          );
        })}
      </svg>
      <figcaption className="legend">
        {keys.map((k) => <span key={k}><i style={{ background: SERIES[k] }} />{k[0].toUpperCase() + k.slice(1)}</span>)}
      </figcaption>
    </figure>
  );
}

/** Donut of the largest slices (rest grouped as "Other") with a legend showing amount and share. */
export function DonutChart({ items, label, maxSlices = 6, colorOf }: {
  items: BreakdownItem[]; label: string; maxSlices?: number; colorOf?: (it: BreakdownItem, i: number) => string;
}) {
  const total = items.reduce((s, it) => s + it.amount, 0);
  const head = items.slice(0, maxSlices);
  const tail = items.slice(maxSlices);
  const slices = head.map((it, i) => ({ name: it.name || "Not specified", amount: it.amount, color: colorOf?.(it, i) ?? it.color ?? PALETTE[i % PALETTE.length] }));
  if (tail.length) slices.push({ name: `Other (${tail.length})`, amount: tail.reduce((s, it) => s + it.amount, 0), color: OTHER });

  const R = 70, C = 2 * Math.PI * R;
  let offset = 0;
  return (
    <figure className="chart donut" data-testid="chart-donut">
      <svg viewBox="0 0 200 200" role="img" aria-label={`${label}: ${slices.map((s) => `${s.name} ${pct(s.amount, total)}%`).join(", ")}`}>
        <g transform="rotate(-90 100 100)">
          {slices.map((s) => {
            const len = (s.amount / total) * C;
            const el = (
              <circle key={s.name} cx="100" cy="100" r={R} fill="none" stroke={s.color} strokeWidth="34"
                strokeDasharray={`${Math.max(0, len - (slices.length > 1 ? 1.5 : 0))} ${C}`} strokeDashoffset={-offset}>
                <title>{`${s.name}: ${formatRupees(s.amount)} (${pct(s.amount, total)}%)`}</title>
              </circle>
            );
            offset += len;
            return el;
          })}
        </g>
        <text x="100" y="96" textAnchor="middle" className="donut-total">{compactRupees(total)}</text>
        <text x="100" y="116" textAnchor="middle" className="axis-label">total</text>
      </svg>
      <figcaption>
        <ul className="legend-list">
          {slices.map((s) => (
            <li key={s.name}>
              <i style={{ background: s.color }} />
              <span className="name">{s.name}</span>
              <span className="amt">{formatRupees(s.amount)}</span>
              <span className="share muted">{pct(s.amount, total)}%</span>
            </li>
          ))}
        </ul>
      </figcaption>
    </figure>
  );
}

/** Horizontal bars, one per item, scaled to the largest. */
export function BarList({ items, label, colorOf }: { items: BreakdownItem[]; label: string; colorOf?: (it: BreakdownItem, i: number) => string }) {
  const max = Math.max(0, ...items.map((i) => i.amount));
  return (
    <ul className="bar-list" aria-label={label} data-testid="chart-bars">
      {items.map((it, i) => (
        <li key={it.id ?? "none"}>
          <div className="bar-head">
            <span className="name">{it.name || "Not specified"}</span>
            <span className="amt">{formatRupees(it.amount)}</span>
          </div>
          <div className="bar-track" role="presentation">
            <div className="bar-fill" style={{ width: `${max > 0 ? Math.max(2, (it.amount / max) * 100) : 0}%`, background: colorOf?.(it, i) ?? PALETTE[i % PALETTE.length] }} />
          </div>
        </li>
      ))}
    </ul>
  );
}

export interface Stack { key: string; name: string; color: string; values: number[] }

/**
 * Stacked bars over time: one bar per period, one coloured block per stack (for the category
 * charts, one per subcategory). `values` of each stack line up with `periods`.
 */
export function StackedBarChart({ periods, stacks, granularity, label, testId = "chart-stacked" }: {
  periods: string[]; stacks: Stack[]; granularity: Granularity; label: string; testId?: string;
}) {
  const W = 640, H = 220, L = 48, R = 10, T = 12, B = 30;
  const totals = periods.map((_, i) => stacks.reduce((s, st) => s + (st.values[i] ?? 0), 0));
  const { top, step } = niceScale(Math.max(0, ...totals));
  const ticks: number[] = [];
  for (let v = 0; v <= top + step / 1000; v += step) ticks.push(v);
  const plotW = W - L - R, plotH = H - T - B;
  const slot = plotW / Math.max(1, periods.length);
  const barW = Math.max(2, Math.min(30, slot * 0.78));
  const y = (v: number) => T + plotH - (v / top) * plotH;
  const every = Math.ceil(periods.length / 8); // thin the labels when there are many periods
  const summary = periods.map((p, i) => (totals[i] > 0 ? `${formatPeriodLong(p, granularity)}: ${formatRupees(totals[i])}` : "")).filter(Boolean).join("; ");

  return (
    <figure className="chart" data-testid={testId}>
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`${label}. ${summary || "No spend"}`} preserveAspectRatio="xMidYMid meet">
        {ticks.map((v) => (
          <g key={v}>
            <line x1={L} x2={W - R} y1={y(v)} y2={y(v)} className="grid-line" />
            <text x={L - 6} y={y(v) + 4} textAnchor="end" className="axis-label">{compactRupees(v)}</text>
          </g>
        ))}
        {periods.map((p, i) => {
          const x = L + i * slot + (slot - barW) / 2;
          let base = T + plotH;
          return (
            <g key={p}>
              {stacks.map((st) => {
                const v = st.values[i] ?? 0;
                if (v <= 0) return null;
                const h = (v / top) * plotH;
                base -= h;
                return (
                  <rect key={st.key} x={x} y={base} width={barW} height={Math.max(h, 0.5)} fill={st.color}>
                    <title>{`${formatPeriodLong(p, granularity)} · ${st.name}: ${formatRupees(v)}`}</title>
                  </rect>
                );
              })}
              {i % every === 0 && <text x={L + i * slot + slot / 2} y={H - 10} textAnchor="middle" className="axis-label">{formatPeriod(p, granularity)}</text>}
            </g>
          );
        })}
      </svg>
    </figure>
  );
}
