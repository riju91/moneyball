import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import { api, ApiError, setSessionHandlers } from "./api";
import { adminMe, participantMe, Signed, session } from "./test/user";
import type { Account } from "./types";

const accounts: Account[] = [{ id: 1, name: "Alpha", participantCount: 2 }, { id: 2, name: "Bravo", participantCount: 1 }];
const renderAccounts = (me = adminMe) =>
  render(<MemoryRouter initialEntries={["/accounts"]}><Signed me={me}><App /></Signed></MemoryRouter>);

beforeEach(() => {
  vi.spyOn(api, "accounts").mockResolvedValue(accounts);
  vi.spyOn(window, "confirm").mockReturnValue(true);
  session.refresh.mockClear();
});
afterEach(() => { vi.restoreAllMocks(); setSessionHandlers({}); });

describe("accounts page", () => {
  it("lists every account with its size and marks the current one", async () => {
    renderAccounts();
    const list = await screen.findByRole("region", { name: "Accounts" });
    const rows = within(list).getAllByRole("listitem");
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent("Alpha");
    expect(rows[0]).toHaveTextContent("Current");
    expect(rows[0]).toHaveTextContent("2 participants");
    expect(rows[1]).toHaveTextContent("1 participant");
    expect(within(rows[0]).queryByRole("button", { name: "Open" })).toBeNull();
    expect(within(rows[1]).getByRole("button", { name: "Open" })).toBeInTheDocument();
  });

  it("is closed to participants", async () => {
    const list = vi.spyOn(api, "accounts");
    renderAccounts(participantMe);
    expect(await screen.findByRole("alert")).toHaveTextContent("Only an administrator");
    expect(list).not.toHaveBeenCalled();
  });

  it("creates an account and refreshes the session", async () => {
    const stored = [...accounts];
    (api.accounts as ReturnType<typeof vi.fn>).mockImplementation(async () => [...stored]);
    const create = vi.spyOn(api, "createAccount").mockImplementation(async (name) => {
      const a = { id: 3, name, participantCount: 0 };
      stored.push(a);
      return a;
    });
    renderAccounts();
    await screen.findByRole("region", { name: "Accounts" });
    await userEvent.type(screen.getByLabelText("New account"), "  Gamma ");
    await userEvent.click(screen.getByRole("button", { name: "Create account" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith("Gamma"));
    expect(await screen.findByText("Account created")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Accounts" })).getByText("Gamma")).toBeInTheDocument();
    expect(session.refresh).toHaveBeenCalled();
    expect(screen.getByLabelText("New account")).toHaveValue("");
  });

  it("does not submit a blank name", async () => {
    const create = vi.spyOn(api, "createAccount");
    renderAccounts();
    await screen.findByRole("region", { name: "Accounts" });
    await userEvent.click(screen.getByRole("button", { name: "Create account" }));
    expect(await screen.findByText("Account name is required")).toBeInTheDocument();
    expect(create).not.toHaveBeenCalled();
  });

  it("shows the server's reason when a name is already taken", async () => {
    vi.spyOn(api, "createAccount").mockRejectedValue(new ApiError(409, "An account named Alpha already exists"));
    renderAccounts();
    await screen.findByRole("region", { name: "Accounts" });
    await userEvent.type(screen.getByLabelText("New account"), "alpha");
    await userEvent.click(screen.getByRole("button", { name: "Create account" }));
    expect(await screen.findByText(/already exists/)).toBeInTheDocument();
  });

  it("renames an account", async () => {
    const rename = vi.spyOn(api, "updateAccount").mockResolvedValue({ id: 2, name: "Bravo 2", participantCount: 1 });
    renderAccounts();
    const row = within(await screen.findByRole("region", { name: "Accounts" })).getByText("Bravo").closest("li")!;
    await userEvent.click(within(row).getByRole("button", { name: "Rename" }));
    const input = screen.getByLabelText("Account name");
    await userEvent.clear(input);
    await userEvent.type(input, " Bravo 2 ");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(rename).toHaveBeenCalledWith(2, "Bravo 2"));
    expect(await screen.findByText("Account renamed")).toBeInTheDocument();
  });

  it("cannot delete until the exact account name is typed", async () => {
    const del = vi.spyOn(api, "deleteAccount").mockResolvedValue();
    renderAccounts();
    const row = within(await screen.findByRole("region", { name: "Accounts" })).getByText("Bravo").closest("li")!;
    await userEvent.click(within(row).getByRole("button", { name: "Delete" }));
    const group = screen.getByRole("group", { name: "Delete Bravo" });
    expect(group).toHaveTextContent(/permanently deletes/);
    const go = within(group).getByRole("button", { name: /Delete account and all its data/ });
    expect(go).toBeDisabled();
    await userEvent.type(within(group).getByLabelText(/Type the account name/), "bravo"); // wrong case
    expect(go).toBeDisabled();
    await userEvent.clear(within(group).getByLabelText(/Type the account name/));
    await userEvent.type(within(group).getByLabelText(/Type the account name/), "Bravo");
    expect(go).toBeEnabled();
    await userEvent.click(go);
    await waitFor(() => expect(del).toHaveBeenCalledWith(2, "Bravo"));
    expect(await screen.findByText("Account deleted")).toBeInTheDocument();
    expect(session.refresh).toHaveBeenCalled();
  });

  it("backs out of a delete without calling the server", async () => {
    const del = vi.spyOn(api, "deleteAccount");
    renderAccounts();
    const row = within(await screen.findByRole("region", { name: "Accounts" })).getByText("Bravo").closest("li")!;
    await userEvent.click(within(row).getByRole("button", { name: "Delete" }));
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("group", { name: "Delete Bravo" })).toBeNull();
    expect(del).not.toHaveBeenCalled();
  });

  it("says so when there are no accounts yet", async () => {
    vi.spyOn(api, "accounts").mockResolvedValue([]);
    renderAccounts();
    expect(await screen.findByText(/No accounts yet/)).toBeInTheDocument();
  });
});
