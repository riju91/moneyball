export type CategoryType = "INCOME" | "EXPENSE" | "INVESTMENT";

export interface Ref { id: number; name: string; color?: string; type?: CategoryType }

export interface Expense {
  id: number;
  date: string; // YYYY-MM-DD
  paymentMethod: string | null;
  amount: number; // rupees
  category: Ref;
  subcategory: Ref;
  description: string;
  recurringExpenseId: number | null;
}

export interface ExpensePayload {
  date: string;
  amount: string; // sent as a decimal string/number
  paymentMethod: string | null;
  categoryId: number;
  subcategoryId: number;
  description: string;
}

export interface Subcategory { id: number; categoryId: number; name: string }
export interface Category { id: number; name: string; color: string; type: CategoryType; subcategories: Subcategory[] }

export interface ExpensePage {
  items: Expense[];
  page: number;
  pageSize: number;
  totalItems: number;
  totalPages: number;
  totalAmount: number;
}

export interface ListFilters {
  categoryId?: string;
  subcategoryId?: string;
  dateFrom?: string;
  dateTo?: string;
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
  paymentMethod: string | null;
  amount: number;
  category: Ref;
  subcategory: Ref;
  description: string;
  expenses: Expense[];
}

export interface Totals { income: number; expense: number; investment: number; savings: number }
export interface Summary { ytd: Totals; month: Totals; filtered: Totals }
