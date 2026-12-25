import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { api } from "../api";
import type { Category, Expense, Recurring } from "../types";

let categories: Category[];
const mkCats = (): Category[] => [
  { id: 1, name: "Food", color: "#f97316", subcategories: [{ id: 10, categoryId: 1, name: "Dining" }] },
  { id: 2, name: "Transport", color: "#0ea5e9", subcategories: [] },
];
const renderAt = (path: string) => render(<MemoryRouter initialEntries={[path]}><App /></MemoryRouter>);

beforeEach(() => {
  categories = mkCats();
  vi.spyOn(api, "categories").mockImplementation(async () => structuredClone(categories));
  vi.spyOn(api, "paymentMethods").mockResolvedValue(["UPI", "CASH"]);
  vi.spyOn(window, "confirm").mockReturnValue(true);
});
afterEach(() => vi.restoreAllMocks());

async function fillBasics() {
  await userEvent.type(screen.getAllByPlaceholderText("0.00")[0], "250");
  const [cat, sub] = screen.getAllByRole("combobox");
  await userEvent.selectOptions(cat, "1");
  await userEvent.selectOptions(sub, "10");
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
      frequency: "WEEKLY", occurrences: 52, amount: "250", categoryId: 1, subcategoryId: 10, paymentMethod: null,
    })));
  });

  it("is not offered when editing", async () => {
    vi.spyOn(api, "getExpense").mockResolvedValue({
      id: 5, date: "2026-03-04", paymentMethod: null, amount: 10, category: { id: 1, name: "Food" },
      subcategory: { id: 10, name: "Dining" }, description: "", recurringExpenseId: null,
    });
    renderAt("/expenses/5/edit");
    await screen.findByRole("heading", { name: "Edit expense" });
    expect(screen.queryByLabelText("Repeat this expense")).not.toBeInTheDocument();
  });
});

describe("series entries", () => {
  const entry: Expense = {
    id: 5, date: "2026-03-04", paymentMethod: "UPI", amount: 10, category: { id: 1, name: "Food" },
    subcategory: { id: 10, name: "Dining" }, description: "Gym", recurringExpenseId: 9,
  };
  const series: Recurring = {
    id: 9, frequency: "MONTHLY", startDate: "2026-03-04", occurrences: 3, paymentMethod: "UPI", amount: 10,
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
    await waitFor(() => expect(bulk).toHaveBeenCalledWith(9, expect.objectContaining({ amount: "10.00", categoryId: 1, subcategoryId: 10 })));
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
    const [cat, sub] = screen.getAllByRole("combobox");
    expect(sub).toBeDisabled();
    await userEvent.selectOptions(cat, "1");
    await userEvent.selectOptions(screen.getAllByRole("combobox")[1], "__new__");
    await userEvent.type(screen.getByLabelText("New subcategory name"), "Coffee");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith(1, "Coffee"));
    await waitFor(() => expect(screen.getAllByRole("combobox")[1]).toHaveValue("99"));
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
    await waitFor(() => expect(create).toHaveBeenCalledWith("Pets", "#6366f1"));

    await userEvent.click(screen.getByRole("button", { name: "Edit category Transport" }));
    const input = screen.getByLabelText("Category name");
    await userEvent.clear(input);
    await userEvent.type(input, "Travel");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(update).toHaveBeenCalledWith(2, "Travel", "#0ea5e9"));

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
    vi.spyOn(api, "deleteCategory").mockRejectedValue(new ApiError(409, "conflict"));
    renderAt("/categories");
    await userEvent.click(await screen.findByRole("button", { name: "Delete category Food" }));
    expect(await screen.findByText(/still in use/)).toBeInTheDocument();
  });
});
