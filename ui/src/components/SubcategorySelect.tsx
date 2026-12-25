import { useState } from "react";
import { api, ApiError } from "../api";
import type { Category } from "../types";

const NEW = "__new__";

interface Props {
  category?: Category;
  value: string;
  onChange: (id: string) => void;
  /** called after a subcategory was created so the parent can refresh its category list */
  onCreated: () => Promise<void> | void;
}

/** Subcategory dropdown with a "+ Add new subcategory…" entry that creates it in the database. */
export default function SubcategorySelect({ category, value, onChange, onCreated }: Props) {
  const [adding, setAdding] = useState(false);
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function add() {
    if (!category) return;
    const n = name.trim();
    if (!n) return setError("Enter a name");
    setBusy(true);
    try {
      const created = await api.createSubcategory(category.id, n);
      await onCreated();
      onChange(String(created.id));
      setAdding(false); setName(""); setError("");
    } catch (e) {
      setError(e instanceof ApiError && e.status === 409 ? "That subcategory already exists" : (e as Error).message);
    } finally { setBusy(false); }
  }

  return (
    <>
      <select value={adding ? NEW : value} disabled={!category}
        onChange={(e) => { if (e.target.value === NEW) { setAdding(true); } else { setAdding(false); onChange(e.target.value); } }}>
        <option value="">{category ? "Select subcategory" : "Choose a category first"}</option>
        {category?.subcategories.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
        {category && <option value={NEW}>+ Add new subcategory…</option>}
      </select>
      {adding && (
        <span className="inline-add">
          <input autoFocus placeholder="New subcategory name" aria-label="New subcategory name" value={name} maxLength={100}
            onChange={(e) => { setName(e.target.value); setError(""); }}
            onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); void add(); } }} />
          <button type="button" className="btn primary sm" disabled={busy} onClick={add}>Add</button>
          <button type="button" className="btn ghost sm" onClick={() => { setAdding(false); setName(""); setError(""); }}>Cancel</button>
          {error && <small className="err" role="alert">{error}</small>}
        </span>
      )}
    </>
  );
}
