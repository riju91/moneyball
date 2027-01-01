package handler

import (
	"net/http"

	"moneyball/backend/internal/domain"
)

type categoryRuleRequest struct {
	Keywords      []string `json:"keywords"`
	CategoryID    int64    `json:"categoryId"`
	SubcategoryID *int64   `json:"subcategoryId"`
	Merchant      string   `json:"merchant"`
	Anywhere      bool     `json:"anywhere"`
}

func (q categoryRuleRequest) input() domain.CategoryRuleInput {
	return domain.CategoryRuleInput{Keywords: q.Keywords, CategoryID: q.CategoryID, SubcategoryID: q.SubcategoryID, Merchant: q.Merchant, Anywhere: q.Anywhere}
}

type categoryRuleResponse struct {
	ID              int64    `json:"id"`
	Position        int      `json:"position"`
	Keywords        []string `json:"keywords"`
	CategoryID      int64    `json:"categoryId"`
	CategoryName    string   `json:"categoryName"`
	CategoryType    string   `json:"categoryType"`
	SubcategoryID   *int64   `json:"subcategoryId"`
	SubcategoryName string   `json:"subcategoryName"`
	Merchant        string   `json:"merchant"`
	Anywhere        bool     `json:"anywhere"`
	// Direction is RECEIVED for an income category and SPENT otherwise.
	Direction string `json:"direction"`
}

func direction(r *domain.CategoryRule) string {
	if r.Received() {
		return "RECEIVED"
	}
	return "SPENT"
}

func toCategoryRuleResponse(r *domain.CategoryRule) categoryRuleResponse {
	kw := r.Keywords
	if kw == nil {
		kw = []string{}
	}
	return categoryRuleResponse{r.ID, r.Position, kw, r.CategoryID, r.CategoryName, r.CategoryType,
		r.SubcategoryID, r.SubcategoryName, r.Merchant, r.Anywhere, direction(r)}
}

func (h *Handler) listCategoryRules(w http.ResponseWriter, r *http.Request) {
	rules, err := h.CategoryRules.List(r.Context())
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	out := make([]categoryRuleResponse, 0, len(rules))
	for i := range rules {
		out = append(out, toCategoryRuleResponse(&rules[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getCategoryRule(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	rule, err := h.CategoryRules.Get(r.Context(), id)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, toCategoryRuleResponse(rule))
}

func (h *Handler) createCategoryRule(w http.ResponseWriter, r *http.Request) {
	var req categoryRuleRequest
	if !decode(w, r, &req) {
		return
	}
	rule, err := h.CategoryRules.Create(r.Context(), req.input())
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, toCategoryRuleResponse(rule))
}

func (h *Handler) updateCategoryRule(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req categoryRuleRequest
	if !decode(w, r, &req) {
		return
	}
	rule, err := h.CategoryRules.Update(r.Context(), id, req.input())
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, toCategoryRuleResponse(rule))
}

func (h *Handler) deleteCategoryRule(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.CategoryRules.Delete(r.Context(), id); err != nil {
		writeError(w, h.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// reorderCategoryRules takes every rule's id in the order they should be tried.
func (h *Handler) reorderCategoryRules(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := h.CategoryRules.Reorder(r.Context(), req.IDs); err != nil {
		writeError(w, h.Logger, err)
		return
	}
	h.listCategoryRules(w, r)
}
