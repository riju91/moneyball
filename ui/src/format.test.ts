import { describe, expect, it } from "vitest";
import { compactRupees, formatMonth, niceScale, formatDate, formatRupees, maxEndDate, occurrenceDates, occurrencesUntil, isCardType, isExpired, paymentLabel, resolveLength, validateExpense, validatePaymentMethod } from "./format";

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
  const count = (n: string, frequency: "WEEKLY" | "MONTHLY" = "MONTHLY") => ({ mode: "count" as const, occurrences: n, endDate: "", frequency });
  const until = (endDate: string, frequency: "WEEKLY" | "MONTHLY" = "MONTHLY") => ({ mode: "date" as const, occurrences: "", endDate, frequency });

  it.each(["2", "12", "52"])("accepts %s occurrences", (n) => {
    expect(validateExpense({ ...ok, recurring: count(n) })).toEqual({});
  });
  it.each(["1", "0", "53", "100", "", "abc", "2.5", "-3"])("rejects %s occurrences", (n) => {
    expect(validateExpense({ ...ok, recurring: count(n) }).occurrences).toBeTruthy();
  });

  it("accepts an end date within 2 years", () => {
    expect(validateExpense({ ...ok, recurring: until("2026-06-01") })).toEqual({});
    expect(validateExpense({ ...ok, recurring: until("2028-01-01") })).toEqual({}); // exactly 2 years, monthly
  });
  it.each([["", "required"], ["2028-01-02", "2 years"], ["2025-12-01", "on or after"], ["2026-01-01", "on or after"], ["2026-01-31", "on or after"]])(
    "rejects end date %s", (end, msg) => {
      expect(validateExpense({ ...ok, recurring: until(end) }).endDate?.toLowerCase()).toContain(msg.toLowerCase());
    });
  it("rejects a weekly end date that would exceed 52 entries", () => {
    expect(validateExpense({ ...ok, recurring: until("2027-01-01", "WEEKLY") }).endDate).toMatch(/more than 52/);
    expect(validateExpense({ ...ok, recurring: until("2026-12-24", "WEEKLY") })).toEqual({}); // 52 entries
  });

  it("resolves lengths", () => {
    expect(resolveLength("2026-01-31", until("2026-05-15"))).toEqual({ count: 4 });
    expect(resolveLength("2026-01-31", count("7")).count).toBe(7);
  });
  it("max end date is 2 years out, clamped for leap days", () => {
    expect(maxEndDate("2026-03-15")).toBe("2028-03-15");
    expect(maxEndDate("2028-02-29")).toBe("2030-02-28");
  });
  it("counts occurrences until a date like the backend", () => {
    expect(occurrencesUntil("2026-01-01", "WEEKLY", "2026-01-29")).toBe(5);
    expect(occurrencesUntil("2026-01-01", "WEEKLY", "2026-01-28")).toBe(4);
    expect(occurrencesUntil("2027-01-31", "MONTHLY", "2027-02-28")).toBe(2);
  });
  it("previews weekly dates", () => {
    expect(occurrenceDates("2026-12-28", "WEEKLY", 3)).toEqual(["2026-12-28", "2027-01-04", "2027-01-11"]);
  });
  it("previews monthly dates, clamping month ends without drift", () => {
    expect(occurrenceDates("2027-01-31", "MONTHLY", 4)).toEqual(["2027-01-31", "2027-02-28", "2027-03-31", "2027-04-30"]);
    expect(occurrenceDates("2027-11-30", "MONTHLY", 4)[3]).toBe("2028-02-29");
  });
});

describe("payment method helpers", () => {
  it("knows which types are cards", () => {
    expect(isCardType("CREDIT_CARD")).toBe(true);
    expect(isCardType("DEBIT_CARD")).toBe(true);
    expect(["UPI", "CASH", "NET_BANKING", "WALLET", "OTHER"].some(isCardType)).toBe(false);
  });

  it("requires bank and four digits for cards only", () => {
    expect(validatePaymentMethod({ type: "UPI", bankName: "", last4: "" })).toEqual({});
    expect(validatePaymentMethod({ type: "NET_BANKING", bankName: "", last4: "" })).toEqual({});
    expect(validatePaymentMethod({ type: "CREDIT_CARD", bankName: "", last4: "" })).toEqual({
      bankName: "Bank name is required for cards",
    });
    expect(validatePaymentMethod({ type: "DEBIT_CARD", bankName: "SBI", last4: "12a4" }).last4).toBeDefined();
    expect(validatePaymentMethod({ type: "DEBIT_CARD", bankName: "SBI", last4: "123" }).last4).toBeDefined();
    // the digits are optional: a card with a bank name and no digits is valid
    expect(validatePaymentMethod({ type: "CREDIT_CARD", bankName: "Amex", last4: "" })).toEqual({});
    expect(validatePaymentMethod({ type: "CREDIT_CARD", bankName: "Amex", last4: "  " })).toEqual({});
    expect(validatePaymentMethod({ type: "DEBIT_CARD", bankName: " SBI ", last4: "1234" })).toEqual({});
    expect(validatePaymentMethod({ type: "", bankName: "", last4: "" }).type).toBeDefined();
  });

  it("detects expired cards against a given day", () => {
    expect(isExpired("2020-01-31", "2026-01-01")).toBe(true);
    expect(isExpired("2026-01-01", "2026-01-01")).toBe(false); // valid through its expiry date
    expect(isExpired("2028-08-31", "2026-01-01")).toBe(false);
    expect(isExpired(null)).toBe(false);
  });
});

describe("chart helpers", () => {
  it("compactRupees uses K, L and Cr", () => {
    expect(compactRupees(0)).toBe("₹0");
    expect(compactRupees(950)).toBe("₹950");
    expect(compactRupees(4500)).toBe("₹4.5K");
    expect(compactRupees(250000)).toBe("₹2.5L");
    expect(compactRupees(12000000)).toBe("₹1.2Cr");
    expect(compactRupees(-4500)).toBe("-₹4.5K");
  });
  it("formatMonth", () => {
    expect(formatMonth("2026-03")).toBe("Mar 26");
    expect(formatMonth("nope")).toBe("nope");
  });
  it("niceScale gives round tick steps that cover the maximum", () => {
    for (const max of [0.5, 7, 99, 1200.5, 50000, 123456, 9876543]) {
      const { top, step } = niceScale(max);
      expect(top).toBeGreaterThanOrEqual(max);
      expect(top / step).toBeLessThanOrEqual(6);
      expect(Math.round(top / step)).toBeCloseTo(top / step, 6); // top is a whole number of steps
    }
    expect(niceScale(50000)).toEqual({ top: 60000, step: 20000 });
    expect(niceScale(0).top).toBeGreaterThan(0); // empty data still draws an axis
  });
});

describe("period labels and shades", () => {
  it("labels a day or week by its first day and a month by month and year", async () => {
    const { formatPeriod, formatPeriodLong } = await import("./format");
    expect(formatPeriod("2026-12-05", "day")).toBe("5 Dec");
    expect(formatPeriod("2026-12-28", "week")).toBe("28 Dec");
    expect(formatPeriod("2026-12-01", "month")).toBe("Dec 26");
    expect(formatPeriodLong("2026-12-05", "day")).toBe("05 Dec 2026");
    expect(formatPeriodLong("2026-12-28", "week")).toBe("Week of 28 Dec 2026");
    expect(formatPeriodLong("2026-12-01", "month")).toBe("Dec 26");
  });
  it("lightens a colour towards white and leaves bad input alone", async () => {
    const { lighten } = await import("./format");
    expect(lighten("#000000", 0)).toBe("#000000");
    expect(lighten("#000000", 1)).toBe("#ffffff");
    expect(lighten("#ff0000", 0.5)).toBe("#ff8080");
    expect(lighten("not a colour", 0.5)).toBe("not a colour");
  });
});
