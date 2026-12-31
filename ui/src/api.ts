import { authHeader, clearCredentials } from "./auth";
import { API_ORIGIN, IS_NATIVE_APP, REQUEST_TIMEOUT_MS } from "./config";
import type { Analytics, Category, CategoryType, Summary, Expense, ExpensePage, ExpensePayload, ListFilters, Participant, PaymentMethod, PaymentMethodPayload, PaymentMethodType, Recurring, RecurringPayload, SeriesLength, Subcategory } from "./types";

export class ApiError extends Error {
  constructor(public status: number, message: string, public fields: Record<string, string> = {}) {
    super(message);
  }
}

const BASE = API_ORIGIN + "/api/v1";

/** Sends an authenticated request; network failures and timeouts become ApiError(0, ...). */
async function send(path: string, init?: RequestInit, creds?: string): Promise<Response> {
  const auth = creds ?? authHeader();
  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(), REQUEST_TIMEOUT_MS);
  try {
    return await fetch(BASE + path, {
      ...init,
      signal: ctrl.signal,
      headers: { "Content-Type": "application/json", ...(auth ? { Authorization: auth } : {}), ...(init?.headers ?? {}) },
    });
  } catch (e) {
    // network failure, CORS rejection or timeout: status 0 means "never got an answer"
    throw new ApiError(0, (e as Error)?.name === "AbortError"
      ? "The server took too long to respond. Please try again."
      : "Cannot reach the server. Check your connection and try again.");
  } finally {
    clearTimeout(timer);
  }
}

/** Turns a non-2xx response into an ApiError (and signs the mobile app out on 401). */
async function fail(res: Response, creds?: string): Promise<never> {
  const body = await res.json().catch(() => null);
  // a rejected session sends the app back to the sign-in screen (not for the sign-in attempt itself)
  if (res.status === 401 && !creds && IS_NATIVE_APP) clearCredentials();
  throw new ApiError(res.status, body?.error?.message ?? res.statusText, body?.error?.fields ?? {});
}

async function request<T>(path: string, init?: RequestInit, creds?: string): Promise<T> {
  const res = await send(path, init, creds);
  if (res.status === 204) return undefined as T;
  if (!res.ok) return fail(res, creds);
  return (await res.json().catch(() => null)) as T;
}

export const api = {
  /** Verifies credentials against a protected endpoint without storing them. */
  checkCredentials: (header: string) => request<unknown>("/categories", undefined, header),
  listExpenses(f: ListFilters): Promise<ExpensePage> {
    const q = new URLSearchParams();
    (Object.entries(f) as [string, string | undefined][]).forEach(([k, v]) => v && q.set(k, v));
    return request(`/expenses?${q.toString()}`);
  },
  /** Every entry matching the filters as a CSV file (page is ignored). */
  async exportExpenses(f: ListFilters): Promise<Blob> {
    const q = new URLSearchParams();
    (Object.entries(f) as [string, string | undefined][]).forEach(([k, v]) => v && k !== "page" && q.set(k, v));
    const res = await send(`/expenses/export?${q.toString()}`, { headers: { Accept: "text/csv" } });
    if (!res.ok) return fail(res);
    return res.blob();
  },
  getExpense: (id: number | string) => request<Expense>(`/expenses/${id}`),
  createExpense: (p: ExpensePayload) => request<Expense>("/expenses", { method: "POST", body: JSON.stringify(p) }),
  updateExpense: (id: number | string, p: ExpensePayload) =>
    request<Expense>(`/expenses/${id}`, { method: "PUT", body: JSON.stringify(p) }),
  deleteExpense: (id: number | string) => request<void>(`/expenses/${id}`, { method: "DELETE" }),
  categories: () => request<Category[]>("/categories"),
  createCategory: (name: string, color: string, type: CategoryType) =>
    request<Category>("/categories", { method: "POST", body: JSON.stringify({ name, color, type }) }),
  updateCategory: (id: number, name: string, color: string, type: CategoryType) =>
    request<Category>(`/categories/${id}`, { method: "PUT", body: JSON.stringify({ name, color, type }) }),
  /** YTD / current month (relative to `today`) plus totals for the given list filters. */
  summary(f: ListFilters, today: string): Promise<Summary> {
    const q = new URLSearchParams({ today });
    (Object.entries(f) as [string, string | undefined][]).forEach(([k, v]) => v && k !== "page" && q.set(k, v));
    return request(`/summary?${q.toString()}`);
  },
  /** Chart data (breakdowns and monthly trend) for the given list filters. */
  analytics(f: ListFilters): Promise<Analytics> {
    const q = new URLSearchParams();
    (Object.entries(f) as [string, string | undefined][]).forEach(([k, v]) => v && k !== "page" && q.set(k, v));
    return request(`/analytics?${q.toString()}`);
  },
  deleteCategory: (id: number) => request<void>(`/categories/${id}`, { method: "DELETE" }),
  createSubcategory: (categoryId: number, name: string) =>
    request<Subcategory>(`/categories/${categoryId}/subcategories`, { method: "POST", body: JSON.stringify({ name }) }),
  updateSubcategory: (id: number, name: string) =>
    request<Subcategory>(`/subcategories/${id}`, { method: "PUT", body: JSON.stringify({ name }) }),
  deleteSubcategory: (id: number) => request<void>(`/subcategories/${id}`, { method: "DELETE" }),
  createRecurring: (p: RecurringPayload) =>
    request<Recurring>("/recurring-expenses", { method: "POST", body: JSON.stringify(p) }),
  getRecurring: (id: number | string) => request<Recurring>(`/recurring-expenses/${id}`),
  updateRecurring: (id: number | string, p: Omit<ExpensePayload, "date"> & SeriesLength) =>
    request<Recurring>(`/recurring-expenses/${id}`, { method: "PUT", body: JSON.stringify(p) }),
  deleteRecurring: (id: number | string) => request<void>(`/recurring-expenses/${id}`, { method: "DELETE" }),
  paymentMethods: (activeOnly = false) => request<PaymentMethod[]>(`/payment-methods${activeOnly ? "?active=true" : ""}`),
  paymentMethodTypes: () => request<PaymentMethodType[]>("/payment-method-types"),
  createPaymentMethod: (p: PaymentMethodPayload) =>
    request<PaymentMethod>("/payment-methods", { method: "POST", body: JSON.stringify(p) }),
  updatePaymentMethod: (id: number, p: PaymentMethodPayload) =>
    request<PaymentMethod>(`/payment-methods/${id}`, { method: "PUT", body: JSON.stringify(p) }),
  deletePaymentMethod: (id: number) => request<void>(`/payment-methods/${id}`, { method: "DELETE" }),
  participants: () => request<Participant[]>("/participants"),
  createParticipant: (name: string) =>
    request<Participant>("/participants", { method: "POST", body: JSON.stringify({ name }) }),
  updateParticipant: (id: number, name: string) =>
    request<Participant>(`/participants/${id}`, { method: "PUT", body: JSON.stringify({ name }) }),
  deleteParticipant: (id: number) => request<void>(`/participants/${id}`, { method: "DELETE" }),
};
