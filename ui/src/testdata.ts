import type { Participant, PaymentMethod } from "./types";

export const people: Participant[] = [{ id: 1, name: "Riju", email: "riju@example.com" }, { id: 2, name: "Maddy", email: "" }];

export const methods: PaymentMethod[] = [
  { id: 1, type: "UPI", name: "UPI", bankName: "", last4: "", nickname: "", belongsTo: null, expiryDate: null, isActive: true },
  { id: 2, type: "CASH", name: "Cash", bankName: "", last4: "", nickname: "", belongsTo: null, expiryDate: null, isActive: true },
  { id: 4, type: "CREDIT_CARD", name: "HDFC Bank Credit Card ••1234", bankName: "HDFC Bank", last4: "1234", nickname: "",
    belongsTo: { id: 1, name: "Riju" }, expiryDate: "2028-08-31", isActive: true },
  { id: 6, type: "DEBIT_CARD", name: "Old SBI Debit Card ••9999", bankName: "SBI", last4: "9999", nickname: "",
    belongsTo: { id: 2, name: "Maddy" }, expiryDate: "2020-01-31", isActive: false },
];
