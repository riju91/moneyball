import { formatRupees } from "../format";
import type { Totals } from "../types";

interface Props { title: string; subtitle?: string; totals?: Totals; accent: string; testId: string }

/** One savings summary card: income, expenses, savings and the invested part of savings. */
export default function TotalsPanel({ title, subtitle, totals, accent, testId }: Props) {
  const money = (n?: number) => (totals && n !== undefined ? formatRupees(n) : "—");
  const negative = (totals?.savings ?? 0) < 0;
  return (
    <section className={`card totals ${accent}`} aria-label={title} data-testid={testId}>
      <header><h3>{title}</h3>{subtitle && <span>{subtitle}</span>}</header>
      <div className="savings">
        <small>Total savings</small>
        <strong className={negative ? "neg" : ""}>{money(totals?.savings)}</strong>
        <em>of which invested {money(totals?.investment)}</em>
      </div>
      <dl>
        <div><dt>Income</dt><dd className="inc">{money(totals?.income)}</dd></div>
        <div><dt>Expenses</dt><dd className="exp">{money(totals?.expense)}</dd></div>
      </dl>
    </section>
  );
}
