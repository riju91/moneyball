import type { Category, Expense, ExpensePage, ExpensePayload, ListFilters } from "./types";

export class ApiError extends Error {
  constructor(public status: number, message: string, public fields: Record<string, string> = {}) {
    super(message);
  }
}

const BASE = "/api/v1";

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(BASE + path, {
    ...init,
    headers: { "Content-Type": "application/json", ...(init?.headers ?? {}) },
  });
  if (res.status === 204) return undefined as T;
  const body = await res.json().catch(() => null);
  if (!res.ok) {
    throw new ApiError(res.status, body?.error?.message ?? res.statusText, body?.error?.fields ?? {});
  }
  return body as T;
}

export const api = {
  listExpenses(f: ListFilters): Promise<ExpensePage> {
    const q = new URLSearchParams();
    (Object.entries(f) as [string, string | undefined][]).forEach(([k, v]) => v && q.set(k, v));
    return request(`/expenses?${q.toString()}`);
  },
  getExpense: (id: number | string) => request<Expense>(`/expenses/${id}`),
  createExpense: (p: ExpensePayload) => request<Expense>("/expenses", { method: "POST", body: JSON.stringify(p) }),
  updateExpense: (id: number | string, p: ExpensePayload) =>
    request<Expense>(`/expenses/${id}`, { method: "PUT", body: JSON.stringify(p) }),
  deleteExpense: (id: number | string) => request<void>(`/expenses/${id}`, { method: "DELETE" }),
  categories: () => request<Category[]>("/categories"),
  paymentMethods: () => request<string[]>("/payment-methods"),
};
