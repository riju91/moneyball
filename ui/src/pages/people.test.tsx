import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { Signed, participantMe } from "../test/user";
import { api, ApiError } from "../api";
import { methods, people } from "../testdata";

const renderAt = (path: string) => render(<MemoryRouter initialEntries={[path]}><Signed><App /></Signed></MemoryRouter>);

beforeEach(() => {
  vi.spyOn(api, "participants").mockResolvedValue(structuredClone(people));
  vi.spyOn(api, "paymentMethods").mockResolvedValue(structuredClone(methods));
  vi.spyOn(window, "confirm").mockReturnValue(true);
});
afterEach(() => vi.restoreAllMocks());

describe("navigation", () => {
  it("links to the participants and payment methods pages", async () => {
    vi.spyOn(api, "categories").mockResolvedValue([]);
    vi.spyOn(api, "listExpenses").mockResolvedValue({ items: [], page: 1, pageSize: 20, totalItems: 0, totalPages: 0, totalAmount: 0 });
    vi.spyOn(api, "summary").mockResolvedValue({
      ytd: { income: 0, expense: 0, investment: 0, savings: 0 }, month: { income: 0, expense: 0, investment: 0, savings: 0 },
      filtered: { income: 0, expense: 0, investment: 0, savings: 0 },
    });
    renderAt("/");
    await userEvent.click(await screen.findByRole("link", { name: "Participants" }));
    expect(await screen.findByRole("heading", { name: "Participants" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("link", { name: "Payment methods" }));
    expect(await screen.findByRole("heading", { name: "Payment methods" })).toBeInTheDocument();
  });
});

describe("participants page", () => {
  it("lists participants", async () => {
    renderAt("/participants");
    expect(await screen.findByText(/Riju/)).toBeInTheDocument();
    expect(screen.getByText(/Maddy/)).toBeInTheDocument();
  });

  it("adds a participant and reloads", async () => {
    const create = vi.spyOn(api, "createParticipant").mockResolvedValue({ id: 3, name: "Sam", email: "sam@example.com" });
    renderAt("/participants");
    await screen.findByText(/Riju/);
    await userEvent.type(screen.getByLabelText("New participant"), "  Sam ");
    await userEvent.type(screen.getByLabelText(/Google email/), " sam@example.com ");
    await userEvent.click(screen.getByRole("button", { name: "Add participant" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith({ name: "Sam", email: "sam@example.com" }));
    expect(await screen.findByText("Participant added")).toBeInTheDocument();
    expect(api.participants).toHaveBeenCalledTimes(2);
  });

  it("does not submit a blank name", async () => {
    const create = vi.spyOn(api, "createParticipant");
    renderAt("/participants");
    await screen.findByText(/Riju/);
    await userEvent.click(screen.getByRole("button", { name: "Add participant" }));
    expect(await screen.findByText("Participant name is required")).toBeInTheDocument();
    expect(create).not.toHaveBeenCalled();
  });

  it("renames and deletes a participant", async () => {
    const update = vi.spyOn(api, "updateParticipant").mockResolvedValue({ id: 1, name: "Riju S", email: "riju@example.com" });
    const del = vi.spyOn(api, "deleteParticipant").mockResolvedValue();
    renderAt("/participants");
    await userEvent.click(await screen.findByRole("button", { name: "Edit participant Riju" }));
    const input = screen.getByLabelText("Participant name");
    await userEvent.clear(input);
    await userEvent.type(input, "Riju S");
    await userEvent.clear(screen.getByLabelText("Participant email"));
    await userEvent.type(screen.getByLabelText("Participant email"), "riju.s@example.com");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(update).toHaveBeenCalledWith(1, { name: "Riju S", email: "riju.s@example.com" }));

    await userEvent.click(await screen.findByRole("button", { name: "Delete participant Maddy" }));
    expect(window.confirm).toHaveBeenCalledWith(expect.stringContaining("Maddy"));
    await waitFor(() => expect(del).toHaveBeenCalledWith(2));
  });

  it("does not delete when the confirmation is declined", async () => {
    vi.spyOn(window, "confirm").mockReturnValue(false);
    const del = vi.spyOn(api, "deleteParticipant");
    renderAt("/participants");
    await userEvent.click(await screen.findByRole("button", { name: "Delete participant Maddy" }));
    expect(del).not.toHaveBeenCalled();
  });

  it("shows the server's explanation when a participant is in use or duplicated", async () => {
    vi.spyOn(api, "deleteParticipant").mockRejectedValue(new ApiError(409, "This participant owns payment methods or has paid expenses; reassign or remove those first"));
    vi.spyOn(api, "createParticipant").mockRejectedValue(new ApiError(409, "A participant with this name already exists"));
    renderAt("/participants");
    await userEvent.click(await screen.findByRole("button", { name: "Delete participant Riju" }));
    expect(await screen.findByText(/owns payment methods or has paid expenses/)).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("New participant"), "Maddy");
    await userEvent.click(screen.getByRole("button", { name: "Add participant" }));
    expect(await screen.findByText(/already exists/)).toBeInTheDocument();
  });

  it("shows a load error", async () => {
    vi.spyOn(api, "participants").mockRejectedValue(new Error("boom"));
    renderAt("/participants");
    expect(await screen.findByText(/boom/)).toBeInTheDocument();
  });
});

describe("payment methods page", () => {
  const card = () => screen.getByRole("region", { name: "Payment method HDFC Bank Credit Card ••1234" });

  it("lists methods with owner, expiry and status flags", async () => {
    renderAt("/payment-methods");
    expect(await screen.findByRole("region", { name: "Payment method UPI" })).toHaveTextContent("Shared");
    expect(card()).toHaveTextContent("Belongs to Riju");
    expect(card()).toHaveTextContent("Credit Card");
    expect(card()).not.toHaveTextContent("Expired");
    const old = screen.getByRole("region", { name: "Payment method Old SBI Debit Card ••9999" });
    expect(old).toHaveTextContent("Inactive");
    expect(old).toHaveTextContent("Expired");
  });

  it("hides the last-4 field for non-card types and requires only the bank for cards", async () => {
    const create = vi.spyOn(api, "createPaymentMethod");
    renderAt("/payment-methods");
    const form = within(await screen.findByRole("form", { name: "New payment method" }));
    expect(form.queryByLabelText(/Last 4 digits/)).not.toBeInTheDocument();
    await userEvent.selectOptions(form.getByLabelText("Type"), "CREDIT_CARD");
    expect(form.getByLabelText(/Last 4 digits/)).toBeInTheDocument();
    await userEvent.click(form.getByRole("button", { name: "Add payment method" }));
    expect(await form.findByText("Bank name is required for cards")).toBeInTheDocument();
    expect(form.queryByText(/last 4 digits of the card/)).not.toBeInTheDocument(); // digits are optional
    expect(create).not.toHaveBeenCalled();
  });

  it("saves a card without the last 4 digits, and rejects partial digits", async () => {
    const create = vi.spyOn(api, "createPaymentMethod").mockResolvedValue(methods[2]);
    renderAt("/payment-methods");
    const form = within(await screen.findByRole("form", { name: "New payment method" }));
    await userEvent.selectOptions(form.getByLabelText("Type"), "CREDIT_CARD");
    expect(form.getByLabelText(/Last 4 digits/).closest("label")).not.toHaveTextContent("*");
    await userEvent.type(form.getByLabelText(/Bank name/), "Amex");
    await userEvent.type(form.getByLabelText(/Last 4 digits/), "12");
    await userEvent.click(form.getByRole("button", { name: "Add payment method" }));
    expect(await form.findByText("Enter exactly 4 digits")).toBeInTheDocument();
    expect(create).not.toHaveBeenCalled();

    await userEvent.clear(form.getByLabelText(/Last 4 digits/));
    await userEvent.click(form.getByRole("button", { name: "Add payment method" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith(expect.objectContaining({ type: "CREDIT_CARD", bankName: "Amex", last4: "" })));
  });

  it("creates a card with owner, nickname and expiry", async () => {
    const create = vi.spyOn(api, "createPaymentMethod").mockResolvedValue(methods[2]);
    renderAt("/payment-methods");
    const form = within(await screen.findByRole("form", { name: "New payment method" }));
    await userEvent.selectOptions(form.getByLabelText("Type"), "CREDIT_CARD");
    await userEvent.type(form.getByLabelText(/Bank name/), " Axis Bank ");
    await userEvent.type(form.getByLabelText(/Last 4 digits/), "98a76"); // non-digits are ignored, max 4
    await userEvent.type(form.getByLabelText("Nickname"), "Travel");
    await userEvent.selectOptions(form.getByLabelText("Belongs to"), "2");
    await userEvent.type(form.getByLabelText("Expiry date"), "2029-01-31");
    await userEvent.click(form.getByRole("button", { name: "Add payment method" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith({
      type: "CREDIT_CARD", bankName: "Axis Bank", last4: "9876", nickname: "Travel", belongsToId: 2, expiryDate: "2029-01-31", isActive: true,
    }));
    expect(await screen.findByText("Payment method added")).toBeInTheDocument();
  });

  it("creates a simple method without card details", async () => {
    const create = vi.spyOn(api, "createPaymentMethod").mockResolvedValue(methods[0]);
    renderAt("/payment-methods");
    const form = within(await screen.findByRole("form", { name: "New payment method" }));
    await userEvent.selectOptions(form.getByLabelText("Type"), "WALLET");
    await userEvent.click(form.getByRole("button", { name: "Add payment method" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith({
      type: "WALLET", bankName: "", last4: "", nickname: "", belongsToId: null, expiryDate: null, isActive: true,
    }));
  });

  it("edits a method, pre-filled from its current values", async () => {
    const update = vi.spyOn(api, "updatePaymentMethod").mockResolvedValue(methods[2]);
    renderAt("/payment-methods");
    await screen.findByRole("region", { name: "Payment method HDFC Bank Credit Card ••1234" });
    await userEvent.click(screen.getByRole("button", { name: "Edit HDFC Bank Credit Card ••1234" }));
    const form = within(screen.getByRole("form", { name: "Edit HDFC Bank Credit Card ••1234" }));
    expect(form.getByLabelText(/Bank name/)).toHaveValue("HDFC Bank");
    expect(form.getByLabelText(/Last 4 digits/)).toHaveValue("1234");
    expect(form.getByLabelText("Belongs to")).toHaveValue("1");
    expect(form.getByLabelText("Expiry date")).toHaveValue("2028-08-31");
    await userEvent.selectOptions(form.getByLabelText("Belongs to"), "2");
    await userEvent.click(form.getByLabelText("Active"));
    await userEvent.click(form.getByRole("button", { name: "Save changes" }));
    await waitFor(() => expect(update).toHaveBeenCalledWith(4, expect.objectContaining({
      type: "CREDIT_CARD", last4: "1234", belongsToId: 2, isActive: false, expiryDate: "2028-08-31",
    })));
  });

  it("cancels editing without saving", async () => {
    const update = vi.spyOn(api, "updatePaymentMethod");
    renderAt("/payment-methods");
    await userEvent.click(await screen.findByRole("button", { name: "Edit UPI" }));
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(update).not.toHaveBeenCalled();
    expect(screen.getByRole("region", { name: "Payment method UPI" })).toBeInTheDocument();
  });

  it("deactivates and reactivates with one click", async () => {
    const update = vi.spyOn(api, "updatePaymentMethod").mockResolvedValue(methods[0]);
    renderAt("/payment-methods");
    await userEvent.click(await screen.findByRole("button", { name: "Deactivate UPI" }));
    await waitFor(() => expect(update).toHaveBeenLastCalledWith(1, expect.objectContaining({ type: "UPI", isActive: false })));
    await userEvent.click(screen.getByRole("button", { name: "Activate Old SBI Debit Card ••9999" }));
    await waitFor(() => expect(update).toHaveBeenLastCalledWith(6, expect.objectContaining({
      type: "DEBIT_CARD", last4: "9999", belongsToId: 2, isActive: true,
    })));
  });

  it("deletes after confirmation and explains when the method is in use", async () => {
    const del = vi.spyOn(api, "deletePaymentMethod").mockRejectedValueOnce(
      new ApiError(409, "This payment method is used by existing expenses; mark it inactive instead"));
    renderAt("/payment-methods");
    await userEvent.click(await screen.findByRole("button", { name: "Delete UPI" }));
    expect(window.confirm).toHaveBeenCalledWith(expect.stringContaining("UPI"));
    expect(await screen.findByText(/mark it inactive instead/)).toBeInTheDocument();
    del.mockResolvedValueOnce();
    await userEvent.click(screen.getByRole("button", { name: "Delete Cash" }));
    await waitFor(() => expect(del).toHaveBeenLastCalledWith(2));
    expect(await screen.findByText("Payment method deleted")).toBeInTheDocument();
  });

  it("shows server-side field errors from a failed save", async () => {
    vi.spyOn(api, "createPaymentMethod").mockRejectedValue(new ApiError(400, "validation failed", { expiryDate: "expiry date is too far in the future" }));
    renderAt("/payment-methods");
    const form = within(await screen.findByRole("form", { name: "New payment method" }));
    await userEvent.click(form.getByRole("button", { name: "Add payment method" }));
    expect(await screen.findByText(/expiry date is too far in the future/)).toBeInTheDocument();
  });
});

describe("participants page for a non-admin", () => {
  it("shows who can sign in but offers no way to change it", async () => {
    render(<MemoryRouter initialEntries={["/participants"]}><Signed me={participantMe}><App /></Signed></MemoryRouter>);
    expect(await screen.findByText(/Riju/)).toBeInTheDocument();
    expect(screen.getByText("riju@example.com")).toBeInTheDocument();
    expect(screen.getByText(/No Google email/)).toBeInTheDocument();
    expect(screen.queryByLabelText("New participant")).toBeNull();
    expect(screen.queryByRole("button", { name: /Edit participant/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Delete participant/ })).toBeNull();
    expect(screen.getByText(/Only an administrator can add/)).toBeInTheDocument();
  });
});
