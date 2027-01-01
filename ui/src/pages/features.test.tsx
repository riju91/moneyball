import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { Signed } from "../test/user";
import { api } from "../api";
import type { Category, Expense, Recurring } from "../types";
import { methods, people } from "../testdata";

let categories: Category[];
const mkCats = (): Category[] => [
  { id: 1, name: "Food", color: "#f97316", type: "EXPENSE", subcategories: [{ id: 10, categoryId: 1, name: "Dining" }] },
  { id: 2, name: "Transport", color: "#0ea5e9", type: "EXPENSE", subcategories: [] },
];
const renderAt = (path: string) => render(<MemoryRouter initialEntries={[path]}><Signed><App /></Signed></MemoryRouter>);

beforeEach(() => {
  categories = mkCats();
  vi.spyOn(api, "categories").mockImplementation(async () => structuredClone(categories));
  vi.spyOn(api, "paymentMethods").mockResolvedValue(methods);
  vi.spyOn(api, "participants").mockResolvedValue(people);
  vi.spyOn(window, "confirm").mockReturnValue(true);
});
afterEach(() => vi.restoreAllMocks());

async function fillBasics() {
  await userEvent.type(screen.getAllByPlaceholderText("0.00")[0], "250");
  await userEvent.selectOptions(await screen.findByRole("option", { name: "Food" }).then(() => screen.getByLabelText(/^Category\b(?! type)/)), "1");
  await userEvent.selectOptions(screen.getByLabelText(/^Subcategory/), "10");
}

describe("recurring expense form", () => {
  it("hides recurrence fields until the checkbox is ticked", async () => {
    renderAt("/expenses/new");
    await screen.findByRole("heading", { name: "Add expense" });
    expect(screen.queryByText(/Number of times/)).not.toBeInTheDocument();
    expect(screen.getByText("Date")).toBeInTheDocument();
    await userEvent.click(screen.getByLabelText("Repeat this expense"));
    expect(screen.getByText(/Number of times \(2–52\)/)).toBeInTheDocument();
    expect(screen.getByText("Frequency")).toBeInTheDocument();
    expect(screen.getByText("Start date")).toBeInTheDocument();
  });

  it("rejects more than 52 occurrences without calling the API", async () => {
    const create = vi.spyOn(api, "createRecurring");
    renderAt("/expenses/new");
    await screen.findByRole("heading", { name: "Add expense" });
    await fillBasics();
    await userEvent.click(screen.getByLabelText("Repeat this expense"));
    const times = screen.getByDisplayValue("12");
    await userEvent.clear(times);
    await userEvent.type(times, "53");
    await userEvent.click(screen.getByRole("button", { name: "Add recurring expenses" }));
    expect(await screen.findByText("Must be between 2 and 52")).toBeInTheDocument();
    expect(create).not.toHaveBeenCalled();
  });

  it("submits a series that ends on a date", async () => {
    const create = vi.spyOn(api, "createRecurring").mockResolvedValue({} as Recurring);
    renderAt("/expenses/new");
    await screen.findByRole("heading", { name: "Add expense" });
    await fillBasics();
    await userEvent.click(screen.getByLabelText("Repeat this expense"));
    await userEvent.selectOptions(screen.getByDisplayValue("After a number of times"), "date");
    expect(screen.queryByLabelText("Number of times")).not.toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("End date"), { target: { value: "2027-03-01" } });
    await userEvent.click(screen.getByRole("button", { name: "Add recurring expenses" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith(expect.objectContaining({ endDate: "2027-03-01" })));
    expect(create.mock.calls[0][0]).not.toHaveProperty("occurrences");
  });

  it("rejects an end date more than 2 years after the start", async () => {
    const create = vi.spyOn(api, "createRecurring");
    renderAt("/expenses/new");
    await screen.findByRole("heading", { name: "Add expense" });
    await fillBasics();
    await userEvent.click(screen.getByLabelText("Repeat this expense"));
    await userEvent.selectOptions(screen.getByDisplayValue("After a number of times"), "date");
    fireEvent.change(screen.getByLabelText("End date"), { target: { value: "2099-01-01" } });
    await userEvent.click(screen.getByRole("button", { name: "Add recurring expenses" }));
    expect(await screen.findByText(/within 2 years/)).toBeInTheDocument();
    expect(create).not.toHaveBeenCalled();
  });

  it("submits a recurring series", async () => {
    const create = vi.spyOn(api, "createRecurring").mockResolvedValue({} as Recurring);
    renderAt("/expenses/new");
    await screen.findByRole("heading", { name: "Add expense" });
    await fillBasics();
    await userEvent.click(screen.getByLabelText("Repeat this expense"));
    const times = screen.getByDisplayValue("12");
    await userEvent.clear(times);
    await userEvent.type(times, "52");
    await userEvent.selectOptions(screen.getAllByRole("combobox").find((s) => within(s).queryByText("Weekly"))!, "WEEKLY");
    await userEvent.click(screen.getByRole("button", { name: "Add recurring expenses" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith(expect.objectContaining({
      frequency: "WEEKLY", occurrences: 52, amount: "250", categoryId: 1, subcategoryId: 10, paymentMethodId: null, paidById: null,
    })));
  });

  it("is not offered when editing", async () => {
    vi.spyOn(api, "getExpense").mockResolvedValue({
      id: 5, date: "2026-03-04", paymentMethod: null, paidBy: null, amount: 10, category: { id: 1, name: "Food" },
      subcategory: { id: 10, name: "Dining" }, description: "", recurringExpenseId: null,
    });
    renderAt("/expenses/5/edit");
    await screen.findByRole("heading", { name: "Edit expense" });
    expect(screen.queryByLabelText("Repeat this expense")).not.toBeInTheDocument();
  });
});

describe("series entries", () => {
  const entry: Expense = {
    id: 5, date: "2026-03-04", paymentMethod: { id: 1, name: "UPI", type: "UPI" }, paidBy: { id: 1, name: "Riju" }, amount: 10, category: { id: 1, name: "Food" },
    subcategory: { id: 10, name: "Dining" }, description: "Gym", recurringExpenseId: 9,
  };
  const series: Recurring = {
    id: 9, frequency: "MONTHLY", startDate: "2026-03-04", endDate: "2026-05-04", occurrences: 3, paymentMethod: { id: 1, name: "UPI", type: "UPI" }, paidBy: { id: 1, name: "Riju" }, amount: 10,
    category: { id: 1, name: "Food" }, subcategory: { id: 10, name: "Dining" }, description: "Gym",
    expenses: [entry, { ...entry, id: 6 }, { ...entry, id: 7 }],
  };
  beforeEach(() => {
    vi.spyOn(api, "getExpense").mockResolvedValue(entry);
    vi.spyOn(api, "getRecurring").mockResolvedValue(series);
  });

  it("shows the series banner and applies edits to all entries", async () => {
    const bulk = vi.spyOn(api, "updateRecurring").mockResolvedValue(series);
    renderAt("/expenses/5/edit");
    expect(await screen.findByText(/Part of a monthly recurring expense/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Apply form values to all entries" }));
    await waitFor(() => expect(bulk).toHaveBeenCalledWith(9, expect.objectContaining({
      amount: "10.00", categoryId: 1, subcategoryId: 10, paymentMethodId: 1, paidById: 1,
    })));
  });

  it("applies a changed payer and payment method to the whole series", async () => {
    const bulk = vi.spyOn(api, "updateRecurring").mockResolvedValue(series);
    renderAt("/expenses/5/edit");
    await screen.findByText(/Part of a monthly recurring expense/);
    await userEvent.selectOptions(screen.getByLabelText("Paid by"), "2");
    await userEvent.selectOptions(screen.getByLabelText(/Payment method/), "2");
    await userEvent.click(screen.getByRole("button", { name: "Apply form values to all entries" }));
    await waitFor(() => expect(bulk).toHaveBeenCalledWith(9, expect.objectContaining({ paymentMethodId: 2, paidById: 2 })));
    expect(window.confirm).toHaveBeenCalledWith(expect.stringContaining("paid by"));
  });

  it("changes the series length (more entries) together with the bulk edit", async () => {
    const bulk = vi.spyOn(api, "updateRecurring").mockResolvedValue(series);
    renderAt("/expenses/5/edit");
    const times = await screen.findByLabelText("Number of times");
    expect(times).toHaveValue("3");
    await userEvent.clear(times);
    await userEvent.type(times, "8");
    expect(screen.getByText(/5 entries will be added/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Apply form values to all entries" }));
    await waitFor(() => expect(bulk).toHaveBeenCalledWith(9, expect.objectContaining({ occurrences: 8 })));
    expect(window.confirm).toHaveBeenCalledWith(expect.stringContaining("5 new entries will be added"));
  });

  it("shrinks the series by end date", async () => {
    const bulk = vi.spyOn(api, "updateRecurring").mockResolvedValue(series);
    renderAt("/expenses/5/edit");
    await userEvent.selectOptions(await screen.findByDisplayValue("After a number of times"), "date");
    fireEvent.change(screen.getByLabelText("End date"), { target: { value: "2026-04-04" } });
    expect(screen.getByText(/1 entries will be removed/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Apply form values to all entries" }));
    await waitFor(() => expect(bulk).toHaveBeenCalledWith(9, expect.objectContaining({ endDate: "2026-04-04" })));
    expect(bulk.mock.calls[0][1]).not.toHaveProperty("occurrences");
  });

  it("does not send length fields when the length is unchanged", async () => {
    const bulk = vi.spyOn(api, "updateRecurring").mockResolvedValue(series);
    renderAt("/expenses/5/edit");
    await userEvent.click(await screen.findByRole("button", { name: "Apply form values to all entries" }));
    await waitFor(() => expect(bulk).toHaveBeenCalled());
    expect(bulk.mock.calls[0][1]).not.toHaveProperty("occurrences");
    expect(bulk.mock.calls[0][1]).not.toHaveProperty("endDate");
  });

  it("blocks an invalid new length (over 52)", async () => {
    const bulk = vi.spyOn(api, "updateRecurring");
    renderAt("/expenses/5/edit");
    const times = await screen.findByLabelText("Number of times");
    await userEvent.clear(times);
    await userEvent.type(times, "60");
    await userEvent.click(screen.getByRole("button", { name: "Apply form values to all entries" }));
    expect(await screen.findByText("Must be between 2 and 52")).toBeInTheDocument();
    expect(bulk).not.toHaveBeenCalled();
  });

  it("deletes the entire series", async () => {
    const del = vi.spyOn(api, "deleteRecurring").mockResolvedValue();
    renderAt("/expenses/5/edit");
    await userEvent.click(await screen.findByRole("button", { name: "Delete entire series" }));
    await waitFor(() => expect(del).toHaveBeenCalledWith(9));
  });

  it("normal Save only updates the single entry", async () => {
    const single = vi.spyOn(api, "updateExpense").mockResolvedValue(entry);
    const bulk = vi.spyOn(api, "updateRecurring");
    renderAt("/expenses/5/edit");
    await userEvent.click(await screen.findByRole("button", { name: "Save changes" }));
    await waitFor(() => expect(single).toHaveBeenCalledWith("5", expect.anything()));
    expect(bulk).not.toHaveBeenCalled();
  });
});

describe("add subcategory from the expense form", () => {
  it("creates the subcategory and selects it", async () => {
    const create = vi.spyOn(api, "createSubcategory").mockImplementation(async (cid, name) => {
      categories[0].subcategories.push({ id: 99, categoryId: cid, name });
      return { id: 99, categoryId: cid, name };
    });
    renderAt("/expenses/new");
    await screen.findByRole("heading", { name: "Add expense" });
    await screen.findByRole("option", { name: "Food" });
    expect(screen.getByLabelText(/^Subcategory/)).toBeDisabled();
    await userEvent.selectOptions(screen.getByLabelText(/^Category\b(?! type)/), "1");
    await userEvent.selectOptions(screen.getByLabelText(/^Subcategory/), "__new__");
    await userEvent.type(screen.getByLabelText("New subcategory name"), "Coffee");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith(1, "Coffee"));
    await waitFor(() => expect(screen.getByLabelText(/^Subcategory/)).toHaveValue("99"));
    expect(screen.queryByLabelText("New subcategory name")).not.toBeInTheDocument();
  });
});

describe("categories page", () => {
  it("lists categories with their subcategories", async () => {
    renderAt("/categories");
    const food = await screen.findByRole("region", { name: "Category Food" });
    expect(within(food).getByText("Dining")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Category Transport" })).toBeInTheDocument();
  });

  it("adds, renames and deletes a category", async () => {
    const create = vi.spyOn(api, "createCategory").mockResolvedValue(categories[0]);
    const update = vi.spyOn(api, "updateCategory").mockResolvedValue(categories[0]);
    const del = vi.spyOn(api, "deleteCategory").mockResolvedValue();
    renderAt("/categories");
    await screen.findByRole("region", { name: "Category Food" });

    await userEvent.type(screen.getByPlaceholderText("e.g. Pets"), "Pets");
    await userEvent.click(screen.getByRole("button", { name: "Add category" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith("Pets", "#6366f1", "EXPENSE"));

    await userEvent.click(screen.getByRole("button", { name: "Edit category Transport" }));
    const input = screen.getByLabelText("Category name");
    await userEvent.clear(input);
    await userEvent.type(input, "Travel");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(update).toHaveBeenCalledWith(2, "Travel", "#0ea5e9", "EXPENSE"));

    await userEvent.click(screen.getByRole("button", { name: "Delete category Transport" }));
    await waitFor(() => expect(del).toHaveBeenCalledWith(2));
  });

  it("adds, renames and deletes a subcategory", async () => {
    const create = vi.spyOn(api, "createSubcategory").mockResolvedValue({ id: 11, categoryId: 1, name: "Snacks" });
    const update = vi.spyOn(api, "updateSubcategory").mockResolvedValue({ id: 10, categoryId: 1, name: "Restaurants" });
    const del = vi.spyOn(api, "deleteSubcategory").mockResolvedValue();
    renderAt("/categories");
    await screen.findByRole("region", { name: "Category Food" });

    await userEvent.type(screen.getByLabelText("New subcategory for Food"), "Snacks");
    await userEvent.click(within(screen.getByRole("region", { name: "Category Food" })).getByRole("button", { name: "Add" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith(1, "Snacks"));

    await userEvent.click(screen.getByRole("button", { name: "Edit subcategory Dining" }));
    const input = screen.getByLabelText("Subcategory name");
    await userEvent.clear(input);
    await userEvent.type(input, "Restaurants");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(update).toHaveBeenCalledWith(10, "Restaurants"));

    await userEvent.click(screen.getByRole("button", { name: "Delete subcategory Dining" }));
    await waitFor(() => expect(del).toHaveBeenCalledWith(10));
  });

  it("explains a delete conflict", async () => {
    const { ApiError } = await import("../api");
    vi.spyOn(api, "deleteCategory").mockRejectedValue(new ApiError(409, "operation conflicts with existing data (duplicate name or resource in use)"));
    renderAt("/categories");
    await userEvent.click(await screen.findByRole("button", { name: "Delete category Food" }));
    expect(await screen.findByText(/still in use/)).toBeInTheDocument();
  });
});

describe("category types", () => {
  it("creates a category with the chosen type", async () => {
    const create = vi.spyOn(api, "createCategory").mockResolvedValue(categories[0]);
    renderAt("/categories");
    await screen.findByRole("region", { name: "Category Food" });
    await userEvent.type(screen.getByPlaceholderText("e.g. Pets"), "Salary");
    await userEvent.selectOptions(screen.getByLabelText("New category type"), "INCOME");
    await userEvent.click(screen.getByRole("button", { name: "Add category" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith("Salary", "#6366f1", "INCOME"));
  });

  it("shows each category's type and edits it", async () => {
    categories[1].type = "INVESTMENT";
    const update = vi.spyOn(api, "updateCategory").mockResolvedValue(categories[0]);
    renderAt("/categories");
    const transport = await screen.findByRole("region", { name: "Category Transport" });
    expect(within(transport).getByText("Investment")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Edit category Transport" }));
    expect(screen.getByLabelText("Category type")).toHaveValue("INVESTMENT");
    await userEvent.selectOptions(screen.getByLabelText("Category type"), "INCOME");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(update).toHaveBeenCalledWith(2, "Transport", "#0ea5e9", "INCOME"));
  });

  it("explains why a type change was refused", async () => {
    const { ApiError } = await import("../api");
    vi.spyOn(api, "updateCategory").mockRejectedValue(new ApiError(409, "cannot change the type of a category that has expenses or recurring series"));
    renderAt("/categories");
    await userEvent.click(await screen.findByRole("button", { name: "Edit category Food" }));
    await userEvent.selectOptions(screen.getByLabelText("Category type"), "INCOME");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText(/cannot change the type/)).toBeInTheDocument();
  });

  it("offers only categories of the chosen type in the expense form", async () => {
    categories.push({ id: 3, name: "Salary", color: "#16a34a", type: "INCOME", subcategories: [{ id: 30, categoryId: 3, name: "Monthly" }] });
    categories.push({ id: 4, name: "Stocks", color: "#2563eb", type: "INVESTMENT", subcategories: [] });
    renderAt("/expenses/new");
    const type = await screen.findByLabelText("Category type");
    const category = screen.getByLabelText(/^Category\b(?! type)/);
    // defaults to expense
    expect(type).toHaveValue("EXPENSE");
    await screen.findByRole("option", { name: "Food" });
    expect(within(category).getByRole("option", { name: "Transport" })).toBeInTheDocument();
    expect(within(category).queryByRole("option", { name: /Salary/ })).toBeNull();
    expect(within(category).queryByRole("option", { name: /Stocks/ })).toBeNull();
    // the dropdown lists all three types
    expect(within(type).getAllByRole("option").map((o) => o.textContent)).toEqual(["Income", "Expense", "Investment"]);

    await userEvent.selectOptions(type, "INCOME");
    expect(within(category).getByRole("option", { name: "Salary" })).toBeInTheDocument();
    expect(within(category).queryByRole("option", { name: "Food" })).toBeNull();
    await userEvent.selectOptions(type, "INVESTMENT");
    expect(within(category).getByRole("option", { name: "Stocks" })).toBeInTheDocument();
    expect(within(category).queryByRole("option", { name: "Salary" })).toBeNull();
  });

  it("clears the chosen category and subcategory when the type changes, and submits an income entry", async () => {
    categories.push({ id: 3, name: "Salary", color: "#16a34a", type: "INCOME", subcategories: [{ id: 30, categoryId: 3, name: "Monthly" }] });
    const create = vi.spyOn(api, "createExpense").mockResolvedValue({ id: 1 } as never);
    renderAt("/expenses/new");
    await screen.findByRole("option", { name: "Food" });
    await userEvent.selectOptions(screen.getByLabelText(/^Category\b(?! type)/), "1");
    await userEvent.selectOptions(screen.getByLabelText(/^Subcategory/), "10");

    await userEvent.selectOptions(screen.getByLabelText("Category type"), "INCOME");
    expect(screen.getByLabelText(/^Category\b(?! type)/)).toHaveValue("");
    expect(screen.getByLabelText(/^Subcategory/)).toHaveValue("");
    expect(screen.getByLabelText(/^Subcategory/)).toBeDisabled();

    await userEvent.type(screen.getAllByPlaceholderText("0.00")[0], "5000");
    await userEvent.selectOptions(screen.getByLabelText(/^Category\b(?! type)/), "3");
    await userEvent.selectOptions(screen.getByLabelText(/^Subcategory/), "30");
    await userEvent.click(screen.getByRole("button", { name: "Add expense" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith(expect.objectContaining({ categoryId: 3, subcategoryId: 30, amount: "5000" })));
  });

  it("keeps validation: a category is still required after picking a type", async () => {
    const create = vi.spyOn(api, "createExpense");
    renderAt("/expenses/new");
    await screen.findByLabelText("Category type");
    await userEvent.type(screen.getAllByPlaceholderText("0.00")[0], "10");
    await userEvent.click(screen.getByRole("button", { name: "Add expense" }));
    expect(await screen.findByText("Category is required")).toBeInTheDocument();
    expect(create).not.toHaveBeenCalled();
  });

  it("shows the category's own type when editing, and says when a type has no categories", async () => {
    categories.push({ id: 3, name: "Salary", color: "#16a34a", type: "INCOME", subcategories: [{ id: 30, categoryId: 3, name: "Monthly" }] });
    vi.spyOn(api, "getExpense").mockResolvedValue({
      id: 9, date: "2026-12-01", amount: 5000, description: "", recurringExpenseId: null, paymentMethod: null, paidBy: null,
      category: { id: 3, name: "Salary", color: "#16a34a", type: "INCOME" }, subcategory: { id: 30, name: "Monthly" },
    } as never);
    renderAt("/expenses/9/edit");
    await waitFor(() => expect(screen.getByLabelText("Category type")).toHaveValue("INCOME"));
    expect(screen.getByLabelText(/^Category\b(?! type)/)).toHaveValue("3");
    expect(screen.getByLabelText(/^Subcategory/)).toHaveValue("30");

    await userEvent.selectOptions(screen.getByLabelText("Category type"), "INVESTMENT");
    expect(screen.getByText(/No investment categories yet/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Add one" }).getAttribute("href")).toBe("/categories");
  });
});
