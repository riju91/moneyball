import { describe, expect, it } from "vitest";
import { formatDate, formatRupees, occurrenceDates, paymentLabel, validateExpense } from "./format";

describe("formatting", () => {
  it("uses Indian digit grouping", () => {
    expect(formatRupees(123456.5).replace(/\s/g, "")).toBe("₹1,23,456.50");
  });
  it("formats dates without timezone drift", () => {
    expect(formatDate("2026-03-04")).toBe("04 Mar 2026");
  });
  it("labels payment methods", () => {
    expect(paymentLabel("CREDIT_CARD")).toBe("Credit Card");
    expect(paymentLabel("UPI")).toBe("UPI");
    expect(paymentLabel(null)).toBe("");
  });
});

describe("validateExpense", () => {
  const ok = { date: "2026-01-01", amount: "10.50", categoryId: "1", subcategoryId: "2" };
  it("accepts required fields only (payment method is optional)", () => {
    expect(validateExpense(ok)).toEqual({});
  });
  it("flags every missing required field", () => {
    expect(Object.keys(validateExpense({ date: "", amount: "", categoryId: "", subcategoryId: "" })).sort())
      .toEqual(["amount", "categoryId", "date", "subcategoryId"]);
  });
  it.each(["0", "-5", "abc", "1.234", "1e3"])("rejects amount %s", (amount) => {
    expect(validateExpense({ ...ok, amount }).amount).toBeTruthy();
  });
});

describe("recurring", () => {
  const ok = { date: "2026-01-01", amount: "10", categoryId: "1", subcategoryId: "2" };
  it.each(["2", "12", "52"])("accepts %s occurrences", (n) => {
    expect(validateExpense({ ...ok, recurring: { occurrences: n } })).toEqual({});
  });
  it.each(["1", "0", "53", "100", "", "abc", "2.5", "-3"])("rejects %s occurrences", (n) => {
    expect(validateExpense({ ...ok, recurring: { occurrences: n } }).occurrences).toBeTruthy();
  });
  it("previews weekly dates", () => {
    expect(occurrenceDates("2026-12-28", "WEEKLY", 3)).toEqual(["2026-12-28", "2027-01-04", "2027-01-11"]);
  });
  it("previews monthly dates, clamping month ends without drift", () => {
    expect(occurrenceDates("2027-01-31", "MONTHLY", 4)).toEqual(["2027-01-31", "2027-02-28", "2027-03-31", "2027-04-30"]);
    expect(occurrenceDates("2027-11-30", "MONTHLY", 4)[3]).toBe("2028-02-29");
  });
});
