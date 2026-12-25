import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { api } from "../api";
import type { ExpensePage } from "../types";

const categories = [
  { id: 1, name: "Food", color: "#f97316", type: "EXPENSE" as const, subcategories: [{ id: 10, categoryId: 1, name: "Dining" }] },
  { id: 2, name: "Transport", color: "#0ea5e9", type: "EXPENSE" as const, subcategories: [{ id: 20, categoryId: 2, name: "Fuel" }] },
];
const page: ExpensePage = {
  items: [
    { id: 5, date: "2026-03-04", paymentMethod: "UPI", amount: 450.5, category: { id: 1, name: "Food", color: "#f97316" }, subcategory: { id: 10, name: "Dining" }, description: "Dinner", recurringExpenseId: null },
    { id: 6, date: "2026-03-03", paymentMethod: null, amount: 99, category: { id: 2, name: "Transport" }, subcategory: { id: 20, name: "Fuel" }, description: "", recurringExpenseId: null },
  ],
  page: 1, pageSize: 20, totalItems: 2, totalPages: 1, totalAmount: 549.5,
};

function renderApp(path = "/") {
  return render(<MemoryRouter initialEntries={[path]}><App /></MemoryRouter>);
}

beforeEach(() => {
  vi.spyOn(api, "categories").mockResolvedValue(categories);
  vi.spyOn(api, "paymentMethods").mockResolvedValue(["UPI", "CASH"]);
  vi.spyOn(api, "listExpenses").mockResolvedValue(page);
  vi.spyOn(api, "summary").mockResolvedValue({
    ytd: { income: 100000, expense: 25000.5, investment: 10000, savings: 74999.5 },
    month: { income: 50000, expense: 60000, investment: 0, savings: -10000 },
    filtered: { income: 0, expense: 549.5, investment: 0, savings: -549.5 },
  });
});
afterEach(() => vi.restoreAllMocks());

describe("expense list", () => {
  it("renders entries, shows a dash for missing payment method, and totals", async () => {
    renderApp();
    expect(await screen.findByText("Dinner")).toBeInTheDocument();
    expect(screen.getByText("UPI")).toBeInTheDocument();
    expect(screen.getByTitle("Payment method not specified")).toBeInTheDocument();
    expect(screen.getAllByText(/549\.50/).length).toBeGreaterThan(0);
  });

  it("applies the category filter through the API", async () => {
    renderApp();
    await screen.findByText("Dinner");
    await userEvent.selectOptions(screen.getAllByRole("combobox")[0], "1");
    await waitFor(() => expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ categoryId: "1" })));
  });

  it("opens the edit page when a row is clicked", async () => {
    vi.spyOn(api, "getExpense").mockResolvedValue({ ...page.items[0] });
    renderApp();
    await userEvent.click(await screen.findByText("Dinner"));
    expect(await screen.findByRole("heading", { name: "Edit expense" })).toBeInTheDocument();
    expect(screen.getByDisplayValue("450.50")).toBeInTheDocument();
    expect(api.getExpense).toHaveBeenCalledWith("5");
  });
});

describe("expense form", () => {
  it("blocks submit and shows errors when required fields are empty", async () => {
    const create = vi.spyOn(api, "createExpense");
    renderApp("/expenses/new");
    await screen.findByRole("heading", { name: "Add expense" });
    await userEvent.click(screen.getByRole("button", { name: "Add expense" }));
    expect(await screen.findByText("Amount is required")).toBeInTheDocument();
    expect(screen.getByText("Category is required")).toBeInTheDocument();
    expect(create).not.toHaveBeenCalled();
  });

  it("submits with only required fields (payment method null)", async () => {
    const create = vi.spyOn(api, "createExpense").mockResolvedValue(page.items[0]);
    render(
      <MemoryRouter initialEntries={["/expenses/new"]}>
        <Routes><Route path="*" element={<App />} /></Routes>
      </MemoryRouter>,
    );
    await screen.findByRole("heading", { name: "Add expense" });
    const [amount] = screen.getAllByPlaceholderText("0.00");
    await userEvent.type(amount, "250");
    const selects = screen.getAllByRole("combobox");
    await userEvent.selectOptions(selects[0], "1");
    await userEvent.selectOptions(selects[1], "10");
    await userEvent.click(screen.getByRole("button", { name: "Add expense" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith(expect.objectContaining({
      amount: "250", paymentMethod: null, categoryId: 1, subcategoryId: 10,
    })));
  });
});
