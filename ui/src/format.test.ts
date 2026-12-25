import { describe, expect, it } from "vitest";
import { formatDate, formatRupees, paymentLabel, validateExpense } from "./format";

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
