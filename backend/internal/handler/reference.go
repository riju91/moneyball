package handler

import (
	"net/http"
)

// referenceResponse is what a sending app needs to name things the way this account does:
// the category tree (with types) and the payment methods that can still be used. It carries
// no amounts, no entries, no participants and no expiry dates.
type referenceResponse struct {
	Categories     []referenceCategory      `json:"categories"`
	PaymentMethods []referencePaymentMethod `json:"paymentMethods"`
}

type referenceCategory struct {
	ID            int64                  `json:"id"`
	Name          string                 `json:"name"`
	Type          string                 `json:"type"`
	Subcategories []referenceSubcategory `json:"subcategories"`
}

type referenceSubcategory struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type referencePaymentMethod struct {
	ID       int64  `json:"id"`
	Type     string `json:"type"`
	Name     string `json:"name"` // display label: the nickname, or "<bank> <type> ••<last4>"
	BankName string `json:"bankName"`
	Last4    string `json:"last4"`
	Nickname string `json:"nickname"`
}

// getReferenceFromKey lists the key's own account's categories and active payment methods, so
// the sender can guess with real names and send ids. Read only, and only this account.
func (h *Handler) getReferenceFromKey(w http.ResponseWriter, r *http.Request) {
	cats, err := h.Categories.List(r.Context())
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	ms, err := h.PaymentMethods.List(r.Context(), true)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	out := referenceResponse{
		Categories:     make([]referenceCategory, 0, len(cats)),
		PaymentMethods: make([]referencePaymentMethod, 0, len(ms)),
	}
	for _, c := range cats {
		rc := referenceCategory{ID: c.ID, Name: c.Name, Type: c.Type, Subcategories: make([]referenceSubcategory, 0, len(c.Subcategories))}
		for _, s := range c.Subcategories {
			rc.Subcategories = append(rc.Subcategories, referenceSubcategory{ID: s.ID, Name: s.Name})
		}
		out.Categories = append(out.Categories, rc)
	}
	for _, m := range ms {
		out.PaymentMethods = append(out.PaymentMethods, referencePaymentMethod{
			ID: m.ID, Type: m.Type, Name: m.Label(), BankName: m.BankName, Last4: m.Last4, Nickname: m.Nickname,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}
