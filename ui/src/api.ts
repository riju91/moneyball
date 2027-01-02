import { REQUEST_TIMEOUT_MS } from "./config";
import type { Account, Analytics, Granularity, SpendSeries, ApiKey, Category, CategoryRule, CategoryRulePayload, CategoryType, Draft, DraftPage, DraftPayload, NewApiKey, Summary, Expense, ExpensePage, ExpensePayload, ListFilters, Me, Participant, PaymentMethod, PaymentMethodPayload, PaymentMethodType, PersonInput, Recurring, RecurringPayload, SeriesLength, Subcategory } from "./types";

export class ApiError extends Error {
  constructor(public status: number, message: string, public fields: Record<string, string> = {}, public code = "") {
    super(message);
  }
}

const BASE = "/api/v1";

/**
 * The session gate registers these: a 401 means the login is gone (sign in again), and
 * ACCOUNT_REQUIRED means an administrator has no account selected yet.
 */
let onUnauthorized: (() => void) | null = null;
let onAccountRequired: (() => void) | null = null;
export function setSessionHandlers(h: { unauthorized?: () => void; accountRequired?: () => void }) {
  onUnauthorized = h.unauthorized ?? null;
  onAccountRequired = h.accountRequired ?? null;
}

/**
 * Sends a request with the session cookie. The X-Requested-With header is the CSRF guard the
 * server requires on writes. Network failures and timeouts become ApiError(0, ...).
 */
async function send(path: string, init?: RequestInit): Promise<Response> {
  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(), REQUEST_TIMEOUT_MS);
  try {
    return await fetch(BASE + path, {
      ...init,
      signal: ctrl.signal,
      credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-Requested-With": "moneyball", ...(init?.headers ?? {}) },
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

/** Turns a non-2xx response into an ApiError, and tells the session gate about 401 / ACCOUNT_REQUIRED. */
async function fail(res: Response, quiet = false): Promise<never> {
  const body = await res.json().catch(() => null);
  const code: string = body?.error?.code ?? "";
  if (!quiet) {
    if (res.status === 401) onUnauthorized?.();
    else if (code === "ACCOUNT_REQUIRED") onAccountRequired?.();
  }
  throw new ApiError(res.status, body?.error?.message ?? res.statusText, body?.error?.fields ?? {}, code);
}

async function request<T>(path: string, init?: RequestInit, quiet = false): Promise<T> {
  const res = await send(path, init);
  if (res.status === 204) return undefined as T;
  if (!res.ok) return fail(res, quiet);
  return (await res.json().catch(() => null)) as T;
}

export const api = {
  /** Who is signed in. A 401 here just means "not signed in", so it does not trigger the handlers. */
  me: () => request<Me>("/auth/me", undefined, true),
  logout: () => request<void>("/auth/logout", { method: "POST" }, true),
  /** Administrators choose the account they work in. */
  selectAccount: (accountId: number) => request<void>("/auth/account", { method: "POST", body: JSON.stringify({ accountId }) }),
  accounts: () => request<Account[]>("/accounts"),
  createAccount: (name: string) => request<Account>("/accounts", { method: "POST", body: JSON.stringify({ name }) }),
  updateAccount: (id: number, name: string) => request<Account>(`/accounts/${id}`, { method: "PUT", body: JSON.stringify({ name }) }),
  /** Deletes the account and everything in it; the exact name must be repeated as confirmation. */
  deleteAccount: (id: number, confirmName: string) =>
    request<void>(`/accounts/${id}?confirmName=${encodeURIComponent(confirmName)}`, { method: "DELETE" }),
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
  /** Spend per category and subcategory over time, at day, week or month level, for the given list filters. */
  spendSeries(f: ListFilters, granularity: Granularity): Promise<SpendSeries> {
    const q = new URLSearchParams({ granularity });
    (Object.entries(f) as [string, string | undefined][]).forEach(([k, v]) => v && k !== "page" && q.set(k, v));
    return request(`/analytics/series?${q.toString()}`);
  },
  /** Drafts waiting for review, newest first. */
  drafts: (page = 1, pageSize = 20) => request<DraftPage>(`/drafts?page=${page}&pageSize=${pageSize}`),
  /** How many drafts are waiting, for the header badge. Never raises: a failure just means "unknown". */
  async pendingDraftCount(): Promise<number | null> {
    try { return (await request<DraftPage>("/drafts?page=1&pageSize=1", undefined, true)).totalItems; }
    catch { return null; }
  },
  getDraft: (id: number | string) => request<Draft>(`/drafts/${id}`),
  updateDraft: (id: number | string, p: DraftPayload) =>
    request<Draft>(`/drafts/${id}`, { method: "PUT", body: JSON.stringify(p) }),
  discardDraft: (id: number | string) => request<void>(`/drafts/${id}`, { method: "DELETE" }),
  /** Turns the draft into a real expense and returns it. */
  approveDraft: (id: number | string) => request<Expense>(`/drafts/${id}/approve`, { method: "POST" }),
  apiKeys: () => request<ApiKey[]>("/api-keys"),
  createApiKey: (name: string, participantId: number | null = null) =>
    request<NewApiKey>("/api-keys", { method: "POST", body: JSON.stringify({ name, participantId }) }),
  revokeApiKey: (id: number) => request<void>(`/api-keys/${id}`, { method: "DELETE" }),
  deleteCategory: (id: number) => request<void>(`/categories/${id}`, { method: "DELETE" }),
  categoryRules: () => request<CategoryRule[]>("/category-rules"),
  createCategoryRule: (p: CategoryRulePayload) =>
    request<CategoryRule>("/category-rules", { method: "POST", body: JSON.stringify(p) }),
  updateCategoryRule: (id: number, p: CategoryRulePayload) =>
    request<CategoryRule>(`/category-rules/${id}`, { method: "PUT", body: JSON.stringify(p) }),
  deleteCategoryRule: (id: number) => request<void>(`/category-rules/${id}`, { method: "DELETE" }),
  /** Every rule id, in the order they should be tried; answers with the list in that order. */
  reorderCategoryRules: (ids: number[]) =>
    request<CategoryRule[]>("/category-rules/reorder", { method: "POST", body: JSON.stringify({ ids }) }),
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
  createParticipant: (p: PersonInput) =>
    request<Participant>("/participants", { method: "POST", body: JSON.stringify(p) }),
  updateParticipant: (id: number, p: PersonInput) =>
    request<Participant>(`/participants/${id}`, { method: "PUT", body: JSON.stringify(p) }),
  deleteParticipant: (id: number) => request<void>(`/participants/${id}`, { method: "DELETE" }),
};
