import { formatDate, maxEndDate, occurrenceDate, MAX_OCCURRENCES, MIN_OCCURRENCES, resolveLength, type LengthInput, type LengthMode } from "../format";

interface Props {
  startDate: string;
  value: LengthInput;
  onChange: (v: LengthInput) => void;
  errors: Record<string, string>;
}

/** "Ends: after N times | on date" input shared by the add form and the series editor. */
export default function SeriesLength({ startDate, value, onChange, errors }: Props) {
  const set = (patch: Partial<LengthInput>) => onChange({ ...value, ...patch });
  const r = startDate ? resolveLength(startDate, value) : {};
  return (
    <>
      <label className="field">
        <span>Ends</span>
        <select value={value.mode} onChange={(e) => set({ mode: e.target.value as LengthMode })}>
          <option value="count">After a number of times</option>
          <option value="date">On a date</option>
        </select>
      </label>
      {value.mode === "count" ? (
        <label className={"field" + (errors.occurrences ? " invalid" : "")}>
          <span>Number of times ({MIN_OCCURRENCES}–{MAX_OCCURRENCES})<b className="req"> *</b></span>
          <input inputMode="numeric" aria-label="Number of times" value={value.occurrences} onChange={(e) => set({ occurrences: e.target.value })} />
          {errors.occurrences && <small className="err" role="alert">{errors.occurrences}</small>}
        </label>
      ) : (
        <label className={"field" + (errors.endDate ? " invalid" : "")}>
          <span>End date<b className="req"> *</b></span>
          <input type="date" aria-label="End date" value={value.endDate} min={startDate || undefined}
            max={startDate ? maxEndDate(startDate) : undefined} onChange={(e) => set({ endDate: e.target.value })} />
          {errors.endDate && <small className="err" role="alert">{errors.endDate}</small>}
        </label>
      )}
      {r.count !== undefined && startDate && (
        <p className="preview">
          {r.count} entries: {formatDate(startDate)}, {formatDate(occurrenceDate(startDate, value.frequency, 1))}
          {r.count > 3 && ", …"}{r.count > 2 && `, ${formatDate(occurrenceDate(startDate, value.frequency, r.count - 1))}`}
        </p>
      )}
    </>
  );
}
