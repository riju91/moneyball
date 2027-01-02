export type CategoryType = "INCOME" | "EXPENSE" | "INVESTMENT";

export interface Ref { id: number; name: string; color?: string; type?: CategoryType }

export type PaymentMethodType = "UPI" | "CASH" | "NET_BANKING" | "CREDIT_CARD" | "DEBIT_CARD" | "WALLET" | "OTHER";

/** A payment method as embedded in an expense: its display name and type. */
export interface PaymentMethodRef { id: number; name: string; type: PaymentMethodType }

export interface Participant { id: number; name: string; email: string }
export interface PersonInput { name: string; email: string }

/** Who is signed in, and which account they are working in. */
export interface Me {
  email: string;
  name: string;
  isAdmin: boolean;
  participant: { id: number; name: string } | null;
  /** null until an administrator picks an account */
  account: { id: number; name: string } | null;
}
export interface Account { id: number; name: string; participantCount: number }

export interface PaymentMethod {
  id: number;
  type: PaymentMethodType;
  name: string; // display label, e.g. "HDFC Bank Credit Card ••1234"
  bankName: string;
  last4: string;
  nickname: string;
  belongsTo: { id: number; name: string } | null;
  expiryDate: string | null; // YYYY-MM-DD
  isActive: boolean;
}

export interface PaymentMethodPayload {
  type: PaymentMethodType;
  bankName: string;
  last4: string;
  nickname: string;
  belongsToId: number | null;
  expiryDate: string | null;
  isActive: boolean;
}

export interface Expense {
  id: number;
  date: string; // YYYY-MM-DD
  paymentMethod: PaymentMethodRef | null;
  paidBy: Ref | null;
  amount: number; // rupees
  category: Ref;
  subcategory: Ref;
  description: string;
  recurringExpenseId: number | null;
}

export interface ExpensePayload {
  date: string;
  amount: string; // sent as a decimal string/number
  paymentMethodId: number | null;
  paidById: number | null;
  categoryId: number;
  subcategoryId: number;
  description: string;
}

export interface Subcategory { id: number; categoryId: number; name: string }
export interface Category { id: number; name: string; color: string; type: CategoryType; subcategories: Subcategory[] }

/** A rule for the apps that send drafts: payee words -> category and subcategory. Tried in `position` order. */
export interface CategoryRule {
  id: number;
  position: number;
  keywords: string[];
  categoryId: number;
  categoryName: string;
  categoryType: CategoryType;
  subcategoryId: number | null;
  subcategoryName: string;
  merchant: string;
  anywhere: boolean;
  /** RECEIVED for an income category, SPENT otherwise. */
  direction: "SPENT" | "RECEIVED";
}
export interface CategoryRulePayload {
  keywords: string[];
  categoryId: number;
  subcategoryId: number | null;
  merchant: string;
  anywhere: boolean;
}

export interface ExpensePage {
  items: Expense[];
  page: number;
  pageSize: number;
  totalItems: number;
  totalPages: number;
  totalAmount: number;
}

export interface ListFilters {
  categoryType?: string; // INCOME, EXPENSE or INVESTMENT
  categoryId?: string;
  subcategoryId?: string;
  dateFrom?: string;
  dateTo?: string;
  paymentMethodId?: string; // an id, or "none"
  paidById?: string;
  page?: string;
}

export type Frequency = "WEEKLY" | "MONTHLY";

/** Series length: provide exactly one of occurrences or endDate. */
export interface SeriesLength { occurrences?: number; endDate?: string }

export interface RecurringPayload extends ExpensePayload, SeriesLength {
  startDate: string;
  frequency: Frequency;
}

export interface Recurring {
  id: number;
  frequency: Frequency;
  startDate: string;
  endDate: string;
  occurrences: number;
  paymentMethod: PaymentMethodRef | null;
  paidBy: Ref | null;
  amount: number;
  category: Ref;
  subcategory: Ref;
  description: string;
  expenses: Expense[];
}

/** What the sending app called things that did not match a category, method or payer exactly. */
export interface DraftHints { category?: string; subcategory?: string; paymentMethod?: string; paidBy?: string }

export type DraftStatus = "PENDING" | "APPROVED" | "DISCARDED";

/** An expense suggested by another app, waiting for someone to review it. */
export interface Draft {
  id: number;
  date: string; // YYYY-MM-DD
  amount: number; // rupees
  category: Ref | null;
  subcategory: Ref | null;
  paymentMethod: PaymentMethodRef | null;
  paidBy: Ref | null;
  description: string;
  source: string;
  externalId: string;
  hints: DraftHints;
  /** true once it has the category and subcategory an expense needs */
  ready: boolean;
  status: DraftStatus;
  expenseId: number | null;
  createdAt: string;
  updatedAt: string;
}

export interface DraftPage { items: Draft[]; page: number; pageSize: number; totalItems: number; totalPages: number }

export interface DraftPayload {
  date: string;
  amount: string;
  categoryId: number | null;
  subcategoryId: number | null;
  paymentMethodId: number | null;
  paidById: number | null;
  description: string;
}

/** A key another app uses to send drafts. The secret itself is only ever shown once, when it is created. */
export interface ApiKey {
  id: number;
  name: string;
  prefix: string;
  createdBy: string;
  createdAt: string;
  lastUsedAt: string | null;
  /** Who the drafts this key sends are paid by, unless the sender names someone; null for nobody. */
  participantId: number | null;
  participantName: string;
}
export interface NewApiKey extends ApiKey { secret: string }

export interface Totals { income: number; expense: number; investment: number; savings: number }
export interface Summary { ytd: Totals; month: Totals; filtered: Totals }

export interface BreakdownItem { id: number | null; name: string; color?: string; amount: number; count: number }
export interface MonthTotals { month: string; income: number; expense: number; investment: number }
export type Granularity = "day" | "week" | "month";
/** One category or subcategory: its total and its spend in each period (`series` lines up with `periods`). */
export interface SeriesNode { id: number; name: string; color?: string; total: number; series: number[]; subcategories?: SeriesNode[] }
/** Spend over time for one category type; a period is named by its first day (YYYY-MM-DD). */
export interface SpendSeries {
  breakdownType: CategoryType;
  granularity: Granularity;
  periods: string[];
  /** the range was longer than the server shows, so only the latest periods are here */
  truncated: boolean;
  categories: SeriesNode[];
}
export interface Analytics {
  /** the category type the three breakdowns describe (the type filter, else EXPENSE) */
  breakdownType: CategoryType;
  byCategory: BreakdownItem[];
  byPaymentMethod: BreakdownItem[];
  byPaidBy: BreakdownItem[];
  monthly: MonthTotals[];
}
