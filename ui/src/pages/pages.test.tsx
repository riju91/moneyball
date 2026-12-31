import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { api } from "../api";
import type { ExpensePage } from "../types";
import { methods, people } from "../testdata";
import { monthStartISO, todayISO } from "../format";

const categories = [
  { id: 1, name: "Food", color: "#f97316", type: "EXPENSE" as const, subcategories: [{ id: 10, categoryId: 1, name: "Dining" }] },
  { id: 2, name: "Transport", color: "#0ea5e9", type: "EXPENSE" as const, subcategories: [{ id: 20, categoryId: 2, name: "Fuel" }] },
];
const page: ExpensePage = {
  items: [
    { id: 5, date: "2026-03-04", paymentMethod: { id: 1, name: "UPI", type: "UPI" as const }, paidBy: { id: 1, name: "Riju" }, amount: 450.5, category: { id: 1, name: "Food", color: "#f97316" }, subcategory: { id: 10, name: "Dining" }, description: "Dinner", recurringExpenseId: null },
    { id: 6, date: "2026-03-03", paymentMethod: null, paidBy: null, amount: 99, category: { id: 2, name: "Transport" }, subcategory: { id: 20, name: "Fuel" }, description: "", recurringExpenseId: null },
  ],
  page: 1, pageSize: 20, totalItems: 2, totalPages: 1, totalAmount: 549.5,
};

function renderApp(path = "/") {
  return render(<MemoryRouter initialEntries={[path]}><App /></MemoryRouter>);
}

beforeEach(() => {
  vi.spyOn(api, "categories").mockResolvedValue(categories);
  vi.spyOn(api, "paymentMethods").mockResolvedValue(methods);
  vi.spyOn(api, "participants").mockResolvedValue(people);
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
    const table = within(screen.getByRole("table"));
    expect(table.getByText("UPI")).toBeInTheDocument();
    expect(table.getByText("Riju")).toBeInTheDocument(); // paid by
    expect(screen.getByTitle("Payment method not specified")).toBeInTheDocument();
    expect(screen.getByTitle("Not specified")).toBeInTheDocument();
    expect(screen.getAllByText(/549\.50/).length).toBeGreaterThan(0);
  });

  it("defaults to the current month, from the 1st until today", async () => {
    renderApp();
    await screen.findByText("Dinner");
    const range = { dateFrom: monthStartISO(), dateTo: todayISO() };
    expect(api.listExpenses).toHaveBeenCalledWith(expect.objectContaining(range));
    expect(api.summary).toHaveBeenCalledWith(expect.objectContaining(range), todayISO());
    expect(screen.getByLabelText("From")).toHaveValue(range.dateFrom);
    expect(screen.getByLabelText("To")).toHaveValue(range.dateTo);
    expect(monthStartISO()).toMatch(/^\d{4}-\d{2}-01$/);
    expect(screen.getByRole("button", { name: "This month" })).toBeDisabled();
  });

  it("keeps explicit filters from the URL instead of the default", async () => {
    renderApp("/?dateFrom=2026-01-01&dateTo=2026-01-31");
    await screen.findByText("Dinner");
    expect(api.listExpenses).toHaveBeenCalledTimes(1);
    expect(api.listExpenses).toHaveBeenCalledWith(expect.objectContaining({ dateFrom: "2026-01-01", dateTo: "2026-01-31" }));
    expect(screen.getByRole("button", { name: "This month" })).toBeEnabled();
  });

  it("Clear shows all time and stays that way; This month restores the default", async () => {
    renderApp();
    await screen.findByText("Dinner");
    await userEvent.click(screen.getByRole("button", { name: "Clear" }));
    await waitFor(() => expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ dateFrom: "", dateTo: "" })));
    expect(screen.getByLabelText("From")).toHaveValue("");
    expect(screen.getByTestId("panel-filtered")).toHaveTextContent("All time");
    expect(screen.getByRole("button", { name: "Clear" })).toBeDisabled();

    await userEvent.click(screen.getByRole("button", { name: "This month" }));
    await waitFor(() => expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ dateFrom: monthStartISO(), dateTo: todayISO() })));
  });

  it("clearing the last date filter by hand also means all time, not the default", async () => {
    renderApp("/?dateFrom=2026-01-01");
    await screen.findByText("Dinner");
    await userEvent.clear(screen.getByLabelText("From"));
    await waitFor(() => expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ dateFrom: "" })));
    expect(screen.getByLabelText("To")).toHaveValue("");
  });

  it("applies the category filter through the API", async () => {
    renderApp();
    await screen.findByText("Dinner");
    await userEvent.selectOptions(screen.getByLabelText("Category"), "1");
    await waitFor(() => expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ categoryId: "1" })));
  });

  it("filters by category type and narrows the category list to that type", async () => {
    vi.mocked(api.categories).mockResolvedValue([
      ...categories,
      { id: 3, name: "Salary", color: "#16a34a", type: "INCOME" as const, subcategories: [{ id: 30, categoryId: 3, name: "Monthly" }] },
    ]);
    renderApp();
    await screen.findByText("Dinner");
    const category = screen.getByLabelText("Category");
    expect(within(category).getByText("Food")).toBeInTheDocument();
    expect(within(category).getByText("Salary")).toBeInTheDocument();

    await userEvent.selectOptions(screen.getByLabelText("Type"), "INCOME");
    await waitFor(() => expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ categoryType: "INCOME" })));
    expect(api.summary).toHaveBeenLastCalledWith(expect.objectContaining({ categoryType: "INCOME" }), expect.any(String));
    expect(within(category).queryByText("Food")).not.toBeInTheDocument();
    expect(within(category).getByText("Salary")).toBeInTheDocument();
    expect(screen.getByTestId("panel-filtered")).toHaveTextContent("Filtered");

    // a category of another type is dropped when the type changes; one of the same type is kept
    await userEvent.selectOptions(category, "3");
    await userEvent.selectOptions(screen.getByLabelText("Type"), "EXPENSE");
    await waitFor(() => expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ categoryType: "EXPENSE", categoryId: "" })));
    await userEvent.selectOptions(category, "1");
    await userEvent.selectOptions(screen.getByLabelText("Type"), "EXPENSE");
    expect(category).toHaveValue("1");

    await userEvent.selectOptions(screen.getByLabelText("Type"), "");
    await waitFor(() => expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ categoryType: "" })));
    expect(within(category).getByText("Salary")).toBeInTheDocument(); // all categories again
  });

  it("restores the type filter from the URL", async () => {
    renderApp("/?categoryType=INVESTMENT&dateFrom=2026-01-01");
    await screen.findByText("Dinner");
    expect(screen.getByLabelText("Type")).toHaveValue("INVESTMENT");
    expect(api.listExpenses).toHaveBeenCalledWith(expect.objectContaining({ categoryType: "INVESTMENT" }));
    expect(screen.getByRole("button", { name: "This month" })).toBeEnabled();
  });

  it("filters by payment method and payer, including 'not specified'", async () => {
    renderApp();
    await screen.findByText("Dinner");
    await userEvent.selectOptions(screen.getByLabelText("Payment method"), "4");
    await waitFor(() => expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ paymentMethodId: "4" })));
    await userEvent.selectOptions(screen.getByLabelText("Paid by"), "2");
    await waitFor(() => expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ paymentMethodId: "4", paidById: "2" })));
    expect(api.summary).toHaveBeenLastCalledWith(expect.objectContaining({ paidById: "2" }), expect.any(String));
    await userEvent.selectOptions(screen.getByLabelText("Payment method"), "none");
    await waitFor(() => expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ paymentMethodId: "none" })));
    await userEvent.click(screen.getByRole("button", { name: "Clear" }));
    await waitFor(() => expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ paymentMethodId: "", paidById: "", dateFrom: "" })));
  });

  it("lists inactive methods in the filter so old entries can still be found", async () => {
    renderApp();
    await screen.findByText("Dinner");
    expect(within(screen.getByLabelText("Payment method")).getByText(/Old SBI Debit Card .*\(inactive\)/)).toBeInTheDocument();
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
      amount: "250", paymentMethodId: null, paidById: null, categoryId: 1, subcategoryId: 10,
    })));
  });

  it("offers only active payment methods and pre-fills the payer from the card's owner", async () => {
    const create = vi.spyOn(api, "createExpense").mockResolvedValue(page.items[0]);
    renderApp("/expenses/new");
    await screen.findByRole("heading", { name: "Add expense" });
    const method = screen.getByLabelText(/Payment method/);
    expect(within(method).queryByText(/Old SBI/)).not.toBeInTheDocument(); // inactive
    expect(within(method).getByText("HDFC Bank Credit Card ••1234 — Riju")).toBeInTheDocument();

    await userEvent.type(screen.getAllByPlaceholderText("0.00")[0], "250");
    await userEvent.selectOptions(screen.getByLabelText(/Category/), "1");
    await userEvent.selectOptions(screen.getByLabelText(/Subcategory/), "10");
    await userEvent.selectOptions(method, "4");
    expect(screen.getByLabelText("Paid by")).toHaveValue("1"); // Riju owns the card
    await userEvent.selectOptions(screen.getByLabelText("Paid by"), "2"); // can be overridden
    await userEvent.click(screen.getByRole("button", { name: "Add expense" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith(expect.objectContaining({
      paymentMethodId: 4, paidById: 2, categoryId: 1, subcategoryId: 10,
    })));
  });

  it("does not overwrite a payer that was already chosen", async () => {
    renderApp("/expenses/new");
    await screen.findByRole("heading", { name: "Add expense" });
    await userEvent.selectOptions(screen.getByLabelText("Paid by"), "2");
    await userEvent.selectOptions(screen.getByLabelText(/Payment method/), "4");
    expect(screen.getByLabelText("Paid by")).toHaveValue("2");
  });

  it("keeps an inactive payment method selectable when editing an entry that uses it", async () => {
    const update = vi.spyOn(api, "updateExpense").mockResolvedValue(page.items[0]);
    vi.spyOn(api, "getExpense").mockResolvedValue({
      ...page.items[0], paymentMethod: { id: 6, name: "Old SBI Debit Card ••9999", type: "DEBIT_CARD" }, paidBy: { id: 2, name: "Maddy" },
    });
    renderApp("/expenses/5/edit");
    await screen.findByRole("heading", { name: "Edit expense" });
    const method = screen.getByLabelText(/Payment method/);
    expect(method).toHaveValue("6");
    expect(within(method).getByText(/Old SBI Debit Card .*\(inactive\)/)).toBeInTheDocument();
    expect(screen.getByLabelText("Paid by")).toHaveValue("2");
    await userEvent.click(screen.getByRole("button", { name: "Save changes" }));
    await waitFor(() => expect(update).toHaveBeenCalledWith("5", expect.objectContaining({ paymentMethodId: 6, paidById: 2 })));
  });
});
