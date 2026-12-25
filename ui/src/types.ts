export interface Ref { id: number; name: string; color?: string }

export interface Expense {
  id: number;
  date: string; // YYYY-MM-DD
  paymentMethod: string | null;
  amount: number; // rupees
  category: Ref;
  subcategory: Ref;
  description: string;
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
export interface Category { id: number; name: string; color: string; subcategories: Subcategory[] }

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
