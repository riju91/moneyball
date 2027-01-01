import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { useToast } from "../components/Toast";
import { typeLabel } from "../format";
import type { Category, CategoryRule, CategoryRulePayload } from "../types";

function errText(e: unknown, what: string): string {
  if (e instanceof ApiError) {
    const first = Object.values(e.fields)[0];
    return first ? `${what}: ${first}` : `${what}: ${e.message}`;
  }
  return `${what}: ${(e as Error).message}`;
}

const words = (text: string) => text.split(/[,\n]/).map((w) => w.trim()).filter(Boolean);

interface FormProps {
  cats: Category[];
  initial?: CategoryRule;
  submitLabel: string;
  onSubmit: (p: CategoryRulePayload) => Promise<boolean>;
  onCancel?: () => void;
}

/** One form for adding and editing: the words, the category and subcategory from this account's own lists. */
function RuleForm({ cats, initial, submitLabel, onSubmit, onCancel }: FormProps) {
  const [text, setText] = useState(initial?.keywords.join(", ") ?? "");
  const [categoryId, setCategoryId] = useState<number | "">(initial?.categoryId ?? "");
  const [subcategoryId, setSubcategoryId] = useState<number | "">(initial?.subcategoryId ?? "");
  const [merchant, setMerchant] = useState(initial?.merchant ?? "");
  const [anywhere, setAnywhere] = useState(initial?.anywhere ?? false);
  const [error, setError] = useState("");
  const cat = cats.find((c) => c.id === categoryId);

  async function submit(ev: React.FormEvent) {
    ev.preventDefault();
    const kw = words(text);
    if (kw.length === 0) return setError("Add at least one word to look for");
    if (categoryId === "") return setError("Choose a category");
    setError("");
    const ok = await onSubmit({ keywords: kw, categoryId, subcategoryId: subcategoryId === "" ? null : subcategoryId, merchant: merchant.trim(), anywhere });
    if (ok && !initial) { setText(""); setCategoryId(""); setSubcategoryId(""); setMerchant(""); setAnywhere(false); }
  }

  return (
    <form className="card rule-form" onSubmit={submit} aria-label={initial ? `Edit rule ${initial.position}` : "New rule"}>
      <label className="wide">When the payee contains (separate words with commas)
        <input type="text" placeholder="e.g. swiggy, zomato" value={text} onChange={(e) => setText(e.target.value)} />
      </label>
      <label>Category
        <select value={categoryId} onChange={(e) => { setCategoryId(e.target.value === "" ? "" : Number(e.target.value)); setSubcategoryId(""); }}>
          <option value="">Choose…</option>
          {cats.map((c) => <option key={c.id} value={c.id}>{c.name} ({typeLabel(c.type)})</option>)}
        </select>
      </label>
      <label>Subcategory
        <select value={subcategoryId} disabled={!cat} onChange={(e) => setSubcategoryId(e.target.value === "" ? "" : Number(e.target.value))}>
          <option value="">Any / none</option>
          {cat?.subcategories.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
        </select>
      </label>
      <label>Name to show (optional)
        <input type="text" placeholder="Replaces the payee text" value={merchant} maxLength={100} onChange={(e) => setMerchant(e.target.value)} />
      </label>
      <label className="check"><input type="checkbox" checked={anywhere} onChange={(e) => setAnywhere(e.target.checked)} /> Also look in the rest of the message</label>
      {error && <div className="alert wide" role="alert">⚠ {error}</div>}
      <div className="form-actions wide">
        <button className="btn primary">{submitLabel}</button>
        {onCancel && <button type="button" className="btn ghost" onClick={onCancel}>Cancel</button>}
      </div>
    </form>
  );
}

export default function CategoryRulesPage() {
  const toast = useToast();
  const [rules, setRules] = useState<CategoryRule[]>([]);
  const [cats, setCats] = useState<Category[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [editing, setEditing] = useState<number | null>(null);

  const load = useCallback(async () => {
    try {
      const [r, c] = await Promise.all([api.categoryRules(), api.categories()]);
      setRules(r); setCats(c); setError("");
    } catch (e) { setError((e as Error).message); }
    finally { setLoading(false); }
  }, []);
  useEffect(() => { void load(); }, [load]);

  async function run(fn: () => Promise<unknown>, ok: string, what: string): Promise<boolean> {
    try { await fn(); toast("success", ok); await load(); return true; }
    catch (e) { toast("error", errText(e, what)); if (e instanceof ApiError && e.status === 409) await load(); return false; }
  }

  async function move(i: number, by: -1 | 1) {
    const ids = rules.map((r) => r.id);
    const j = i + by;
    if (j < 0 || j >= ids.length) return;
    [ids[i], ids[j]] = [ids[j], ids[i]];
    try { setRules(await api.reorderCategoryRules(ids)); }
    catch (e) { toast("error", errText(e, "Could not move the rule")); await load(); }
  }

  async function remove(r: CategoryRule) {
    if (!window.confirm(`Delete the rule for "${r.keywords.join(", ")}"?`)) return;
    await run(() => api.deleteCategoryRule(r.id), "Rule deleted", "Could not delete the rule");
  }

  return (
    <>
      <div className="page-head"><h1>Category rules</h1></div>
      <p className="muted rules-intro">
        Apps that send you draft expenses, such as the Android SMS reader, download these rules and use them to guess a category and
        subcategory from the payee. The first rule whose words appear in the payee wins, so put specific rules first.
        Rules always point at your own categories; deleting a category deletes its rules.
      </p>

      {!loading && !error && (cats.length > 0 ? (
        <RuleForm cats={cats} submitLabel="Add rule"
          onSubmit={(p) => run(() => api.createCategoryRule(p), "Rule added", "Could not add the rule")} />
      ) : (
        <p className="empty">Add a category on the Categories page first: a rule files into one of them.</p>
      ))}

      {error && <div className="alert">⚠ {error}</div>}
      {loading && <p className="empty">Loading…</p>}
      {!loading && rules.length === 0 && !error && <p className="empty">No rules yet. Apps fall back to matching the payee against your subcategory and category names.</p>}

      {rules.length > 0 && (
        <section className="card" aria-label="Category rules">
          <ol className="simple-list rule-list">
            {rules.map((r, i) => editing === r.id ? (
              <li key={r.id} className="rule-row"><RuleForm cats={cats} initial={r} submitLabel="Save"
                onSubmit={async (p) => { const ok = await run(() => api.updateCategoryRule(r.id, p), "Rule updated", "Could not update the rule"); if (ok) setEditing(null); return ok; }}
                onCancel={() => setEditing(null)} /></li>
            ) : (
              <li key={r.id} className="sub-row rule-row">
                <span className="rule-no" aria-hidden="true">{i + 1}</span>
                <span className="name">
                  <strong>{r.keywords.join(", ")}</strong>
                  <span className="muted small person-email">
                    → {r.categoryName}{r.subcategoryName ? ` › ${r.subcategoryName}` : ""}
                    {r.merchant ? ` · shown as "${r.merchant}"` : ""}
                    {" "}<span className={`type-tag t-${r.categoryType.toLowerCase()}`}>{r.direction === "RECEIVED" ? "Money received" : typeLabel(r.categoryType)}</span>
                    {r.anywhere && <span className="chip any-chip">anywhere in the text</span>}
                  </span>
                </span>
                <span className="rule-actions">
                  <button className="link-btn" disabled={i === 0} onClick={() => void move(i, -1)} aria-label={`Move rule ${i + 1} up`}>↑</button>
                  <button className="link-btn" disabled={i === rules.length - 1} onClick={() => void move(i, 1)} aria-label={`Move rule ${i + 1} down`}>↓</button>
                  <button className="link-btn" onClick={() => setEditing(r.id)} aria-label={`Edit rule ${i + 1}`}>Edit</button>
                  <button className="link-btn del" onClick={() => void remove(r)} aria-label={`Delete rule ${i + 1}`}>Delete</button>
                </span>
              </li>
            ))}
          </ol>
        </section>
      )}
    </>
  );
}
