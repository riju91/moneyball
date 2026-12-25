import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { useToast } from "../components/Toast";
import { typeLabel } from "../format";
import type { Category, CategoryType } from "../types";

const TYPES: CategoryType[] = ["EXPENSE", "INCOME", "INVESTMENT"];

function TypeSelect({ value, onChange, label }: { value: CategoryType; onChange: (t: CategoryType) => void; label: string }) {
  return (
    <select value={value} aria-label={label} onChange={(e) => onChange(e.target.value as CategoryType)}>
      {TYPES.map((t) => <option key={t} value={t}>{typeLabel(t)}</option>)}
    </select>
  );
}

const DEFAULT_COLOR = "#6366f1";

function errText(e: unknown, what: string): string {
  if (e instanceof ApiError) {
    if (e.status === 409) {
      // specific server messages (e.g. type change blocked) are shown as-is; generic ones get guidance
      return e.message.startsWith("operation conflicts")
        ? `${what}: name already exists, or it is still in use (remove its subcategories/expenses first)`
        : `${what}: ${e.message}`;
    }
    const first = Object.values(e.fields)[0];
    return first ? `${what}: ${first}` : `${what}: ${e.message}`;
  }
  return `${what}: ${(e as Error).message}`;
}

export default function CategoriesPage() {
  const toast = useToast();
  const [cats, setCats] = useState<Category[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [newName, setNewName] = useState("");
  const [newColor, setNewColor] = useState(DEFAULT_COLOR);
  const [newType, setNewType] = useState<CategoryType>("EXPENSE");

  const load = useCallback(async () => {
    try { setCats(await api.categories()); setError(""); }
    catch (e) { setError((e as Error).message); }
    finally { setLoading(false); }
  }, []);
  useEffect(() => { void load(); }, [load]);

  /** runs an action, then reloads; failures surface as toasts */
  async function run(fn: () => Promise<unknown>, ok: string, what: string): Promise<boolean> {
    try { await fn(); toast("success", ok); await load(); return true; }
    catch (e) { toast("error", errText(e, what)); return false; }
  }

  async function addCategory(ev: React.FormEvent) {
    ev.preventDefault();
    if (!newName.trim()) return toast("error", "Category name is required");
    if (await run(() => api.createCategory(newName.trim(), newColor, newType), "Category added", "Could not add category")) {
      setNewName(""); setNewColor(DEFAULT_COLOR); setNewType("EXPENSE");
    }
  }

  return (
    <>
      <div className="page-head"><h1>Categories</h1></div>

      <form className="card cat-add" onSubmit={addCategory}>
        <label>New category
          <input type="text" placeholder="e.g. Pets" value={newName} maxLength={100} onChange={(e) => setNewName(e.target.value)} />
        </label>
        <label>Type
          <TypeSelect value={newType} onChange={setNewType} label="New category type" />
        </label>
        <label>Colour
          <input type="color" value={newColor} aria-label="New category colour" onChange={(e) => setNewColor(e.target.value)} />
        </label>
        <button className="btn primary">Add category</button>
      </form>

      {error && <div className="alert">⚠ {error}</div>}
      {loading && <p className="empty">Loading…</p>}
      {!loading && cats.length === 0 && !error && <p className="empty">No categories yet.</p>}

      {cats.map((c) => <CategoryCard key={c.id} cat={c} run={run} />)}
    </>
  );
}

type Run = (fn: () => Promise<unknown>, ok: string, what: string) => Promise<boolean>;

function CategoryCard({ cat, run }: { cat: Category; run: Run }) {
  const [editing, setEditing] = useState(false);
  const [name, setName] = useState(cat.name);
  const [color, setColor] = useState(cat.color);
  const [type, setType] = useState<CategoryType>(cat.type);
  const [subName, setSubName] = useState("");

  async function save() {
    if (await run(() => api.updateCategory(cat.id, name.trim(), color, type), "Category updated", "Could not update category")) setEditing(false);
  }
  async function remove() {
    if (!window.confirm(`Delete category "${cat.name}"?`)) return;
    await run(() => api.deleteCategory(cat.id), "Category deleted", "Could not delete category");
  }
  async function addSub(ev: React.FormEvent) {
    ev.preventDefault();
    if (!subName.trim()) return;
    if (await run(() => api.createSubcategory(cat.id, subName.trim()), "Subcategory added", "Could not add subcategory")) setSubName("");
  }

  return (
    <section className="card cat-card" style={{ ["--c" as string]: cat.color }} aria-label={`Category ${cat.name}`}>
      <div className="cat-head">
        {editing ? (
          <div className="edit-row">
            <input type="text" value={name} maxLength={100} aria-label="Category name" onChange={(e) => setName(e.target.value)} />
            <TypeSelect value={type} onChange={setType} label="Category type" />
            <input type="color" value={color} aria-label="Category colour" onChange={(e) => setColor(e.target.value)} />
            <button className="btn primary sm" onClick={save}>Save</button>
            <button className="btn ghost sm" onClick={() => { setEditing(false); setName(cat.name); setColor(cat.color); setType(cat.type); }}>Cancel</button>
          </div>
        ) : (
          <>
            <h2>{cat.name}</h2>
            <span className={`type-tag t-${cat.type.toLowerCase()}`}>{typeLabel(cat.type)}</span>
            <span className="muted">{cat.subcategories.length} subcategories</span>
            <button className="link-btn" onClick={() => setEditing(true)} aria-label={`Edit category ${cat.name}`}>Edit</button>
            <button className="link-btn del" onClick={remove} aria-label={`Delete category ${cat.name}`}>Delete</button>
          </>
        )}
      </div>
      <ul className="sub-list">
        {cat.subcategories.map((s) => <SubRow key={s.id} id={s.id} name={s.name} run={run} />)}
        {cat.subcategories.length === 0 && <li className="muted sub-row">No subcategories yet</li>}
      </ul>
      <form className="sub-add" onSubmit={addSub}>
        <input type="text" placeholder={`Add subcategory to ${cat.name}`} aria-label={`New subcategory for ${cat.name}`}
          value={subName} maxLength={100} onChange={(e) => setSubName(e.target.value)} />
        <button className="btn ghost sm">Add</button>
      </form>
    </section>
  );
}

function SubRow({ id, name, run }: { id: number; name: string; run: Run }) {
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState(name);
  async function save() {
    if (await run(() => api.updateSubcategory(id, value.trim()), "Subcategory updated", "Could not update subcategory")) setEditing(false);
  }
  async function remove() {
    if (!window.confirm(`Delete subcategory "${name}"?`)) return;
    await run(() => api.deleteSubcategory(id), "Subcategory deleted", "Could not delete subcategory");
  }
  return (
    <li className="sub-row">
      {editing ? (
        <span className="edit-row">
          <input type="text" value={value} maxLength={100} aria-label="Subcategory name" onChange={(e) => setValue(e.target.value)} />
          <button className="btn primary sm" onClick={save}>Save</button>
          <button className="btn ghost sm" onClick={() => { setEditing(false); setValue(name); }}>Cancel</button>
        </span>
      ) : (
        <>
          <span className="name">{name}</span>
          <button className="link-btn" onClick={() => setEditing(true)} aria-label={`Edit subcategory ${name}`}>Edit</button>
          <button className="link-btn del" onClick={remove} aria-label={`Delete subcategory ${name}`}>Delete</button>
        </>
      )}
    </li>
  );
}
