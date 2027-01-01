package handler

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"moneyball/backend/internal/domain"
)

// ---- payloads ----

// draftSubmitRequest is what another app sends. Every reference is an id or a name.
type draftSubmitRequest struct {
	Date            string      `json:"date"`
	Amount          json.Number `json:"amount"`
	CategoryID      *int64      `json:"categoryId"`
	Category        string      `json:"category"`
	SubcategoryID   *int64      `json:"subcategoryId"`
	Subcategory     string      `json:"subcategory"`
	PaymentMethodID *int64      `json:"paymentMethodId"`
	PaymentMethod   string      `json:"paymentMethod"`
	// PaymentMethodType is UPI, CASH, NET_BANKING, CREDIT_CARD, DEBIT_CARD, WALLET or OTHER; with
	// PaymentMethodLast4 it picks a method when the name does not.
	PaymentMethodType  string `json:"paymentMethodType"`
	PaymentMethodLast4 string `json:"paymentMethodLast4"`
	PaidByID           *int64 `json:"paidById"`
	PaidBy             string `json:"paidBy"`
	Description        string `json:"description"`
	Source             string `json:"source"`
	ExternalID         string `json:"externalId"`
}

// parseDateAmount reads the two fields every draft payload has.
func parseDateAmount(date string, amount json.Number, ve *domain.ValidationError) (time.Time, int64) {
	var d time.Time
	var paise int64
	if date == "" {
		ve.Add("date", "date is required")
	} else if t, err := time.Parse(dateLayout, date); err != nil {
		ve.Add("date", "date must be in YYYY-MM-DD format")
	} else {
		d = t
	}
	if amount == "" {
		ve.Add("amount", "amount is required")
	} else if p, err := parseRupees(amount.String()); err != nil {
		ve.Add("amount", err.Error())
	} else {
		paise = p
	}
	return d, paise
}

func checkID(ve *domain.ValidationError, field string, id *int64) {
	if id != nil && *id <= 0 {
		ve.Add(field, "must be a positive id")
	}
}

func (r draftSubmitRequest) toSubmission() (domain.DraftSubmission, *domain.ValidationError) {
	ve := domain.NewValidationError()
	in := domain.DraftSubmission{
		CategoryID: r.CategoryID, Category: r.Category, SubcategoryID: r.SubcategoryID, Subcategory: r.Subcategory,
		PaymentMethodID: r.PaymentMethodID, PaymentMethod: r.PaymentMethod, PaidByID: r.PaidByID, PaidBy: r.PaidBy,
		PaymentMethodType: r.PaymentMethodType, PaymentMethodLast4: r.PaymentMethodLast4,
		Description: r.Description, Source: r.Source, ExternalID: r.ExternalID,
	}
	in.Date, in.AmountPaise = parseDateAmount(r.Date, r.Amount, ve)
	checkID(ve, "categoryId", r.CategoryID)
	checkID(ve, "subcategoryId", r.SubcategoryID)
	checkID(ve, "paymentMethodId", r.PaymentMethodID)
	checkID(ve, "paidById", r.PaidByID)
	return in, ve
}

// draftEditRequest is what the review screen saves.
type draftEditRequest struct {
	Date            string      `json:"date"`
	Amount          json.Number `json:"amount"`
	CategoryID      *int64      `json:"categoryId"`
	SubcategoryID   *int64      `json:"subcategoryId"`
	PaymentMethodID *int64      `json:"paymentMethodId"`
	PaidByID        *int64      `json:"paidById"`
	Description     string      `json:"description"`
}

func (r draftEditRequest) toEdit() (domain.DraftEdit, *domain.ValidationError) {
	ve := domain.NewValidationError()
	in := domain.DraftEdit{CategoryID: r.CategoryID, SubcategoryID: r.SubcategoryID,
		PaymentMethodID: r.PaymentMethodID, PaidByID: r.PaidByID, Description: r.Description}
	in.Date, in.AmountPaise = parseDateAmount(r.Date, r.Amount, ve)
	checkID(ve, "categoryId", r.CategoryID)
	checkID(ve, "subcategoryId", r.SubcategoryID)
	checkID(ve, "paymentMethodId", r.PaymentMethodID)
	checkID(ve, "paidById", r.PaidByID)
	return in, ve
}

type draftResponse struct {
	ID            int64             `json:"id"`
	Date          string            `json:"date"`
	Amount        Rupees            `json:"amount"`
	Category      *domain.Ref       `json:"category"`
	Subcategory   *domain.Ref       `json:"subcategory"`
	PaymentMethod *domain.Ref       `json:"paymentMethod"`
	PaidBy        *domain.Ref       `json:"paidBy"`
	Description   string            `json:"description"`
	Source        string            `json:"source"`
	ExternalID    string            `json:"externalId"`
	Hints         domain.DraftHints `json:"hints"`
	// Ready: has a category and a subcategory, so it can be added to the expenses as it is.
	Ready     bool      `json:"ready"`
	Status    string    `json:"status"`
	ExpenseID *int64    `json:"expenseId"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func toDraftResponse(d *domain.Draft) draftResponse {
	return draftResponse{
		ID: d.ID, Date: d.Date.Format(dateLayout), Amount: Rupees(d.AmountPaise),
		Category: d.Category, Subcategory: d.Subcategory, PaymentMethod: d.PaymentMethod, PaidBy: d.PaidBy,
		Description: d.Description, Source: d.Source, ExternalID: d.ExternalID, Hints: d.Hints,
		Ready: d.Ready(), Status: d.Status, ExpenseID: d.ExpenseID, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
	}
}

// draftSubmitResponse tells the other app whether this call created the draft or found it.
type draftSubmitResponse struct {
	draftResponse
	Duplicate bool `json:"duplicate"`
}

type draftListResponse struct {
	Items      []draftResponse `json:"items"`
	Page       int             `json:"page"`
	PageSize   int             `json:"pageSize"`
	TotalItems int             `json:"totalItems"`
	TotalPages int             `json:"totalPages"`
}

// ---- other apps: API key authentication ----

// requireAPIKey lets a request through only with a valid `Authorization: Bearer <key>`. It
// looks at nothing else: a browser session cookie does not count here, and a key does not
// count anywhere else. That is why these routes need no CSRF header: there is no ambient
// credential for a cross-site page to ride on.
func (h *Handler) requireAPIKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deny := func() {
			w.Header().Set("WWW-Authenticate", `Bearer realm="moneyball"`)
			writeJSON(w, http.StatusUnauthorized, errorBody{errorDetail{Code: "UNAUTHORIZED", Message: "a valid API key is required"}})
		}
		scheme, secret, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		secret = strings.TrimSpace(secret)
		if !strings.EqualFold(scheme, "Bearer") || secret == "" {
			deny()
			return
		}
		p, err := h.APIKeys.Authenticate(r.Context(), secret)
		if errors.Is(err, domain.ErrNotFound) {
			deny()
			return
		}
		if err != nil {
			writeError(w, h.Logger, err)
			return
		}
		ctx := domain.WithAccount(domain.WithAPIKey(r.Context(), p), p.AccountID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *Handler) createDraftFromKey(w http.ResponseWriter, r *http.Request) {
	key, _ := domain.APIKeyFrom(r.Context())
	var req draftSubmitRequest
	if !decode(w, r, &req) {
		return
	}
	in, ve := req.toSubmission()
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	in.APIKeyID = &key.KeyID
	// the key's participant is the payer unless the sender names one itself
	if in.PaidByID == nil && strings.TrimSpace(in.PaidBy) == "" {
		in.PaidByID = key.ParticipantID
	}
	if strings.TrimSpace(in.Source) == "" {
		in.Source = key.Name // external ids are unique per source, and a key is its own source by default
	}
	d, created, err := h.Drafts.Submit(r.Context(), in)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	writeJSON(w, status, draftSubmitResponse{toDraftResponse(d), !created})
}

func (h *Handler) getDraftFromKey(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	key, _ := domain.APIKeyFrom(r.Context())
	d, err := h.Drafts.GetOwn(r.Context(), id, key.KeyID)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, toDraftResponse(d))
}

// ---- people: review ----

func (h *Handler) listDrafts(w http.ResponseWriter, r *http.Request) {
	f, ve := parseFilter(r) // reuses the page / pageSize parsing; the other filters do not apply
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	page, err := h.Drafts.List(r.Context(), f.Page, f.PageSize)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	pageNo, size := max(f.Page, 1), f.PageSize
	if size < 1 {
		size = 20
	}
	size = min(size, 100)
	resp := draftListResponse{Items: make([]draftResponse, 0, len(page.Items)), Page: pageNo, PageSize: size,
		TotalItems: page.Total, TotalPages: int(math.Ceil(float64(page.Total) / float64(size)))}
	for i := range page.Items {
		resp.Items = append(resp.Items, toDraftResponse(&page.Items[i]))
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) getDraft(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	d, err := h.Drafts.Get(r.Context(), id)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, toDraftResponse(d))
}

func (h *Handler) updateDraft(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req draftEditRequest
	if !decode(w, r, &req) {
		return
	}
	in, ve := req.toEdit()
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	d, err := h.Drafts.Update(r.Context(), id, in)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, toDraftResponse(d))
}

func (h *Handler) discardDraft(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.Drafts.Discard(r.Context(), id); err != nil {
		writeError(w, h.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) approveDraft(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	e, err := h.Drafts.Approve(r.Context(), id)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, toExpenseResponse(e))
}

// ---- administrators: API keys ----

type apiKeyRequest struct {
	Name          string `json:"name"`
	ParticipantID *int64 `json:"participantId"`
}

type apiKeyResponse struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedBy  string     `json:"createdBy"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	// the participant the key's drafts are paid by; null and "" when it has none
	ParticipantID   *int64 `json:"participantId"`
	ParticipantName string `json:"participantName"`
}

func toAPIKeyResponse(k *domain.APIKey) apiKeyResponse {
	return apiKeyResponse{k.ID, k.Name, k.Prefix, k.CreatedBy, k.CreatedAt, k.LastUsedAt, k.ParticipantID, k.ParticipantName}
}

func (h *Handler) listAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := h.APIKeys.List(r.Context())
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	out := make([]apiKeyResponse, 0, len(keys))
	for i := range keys {
		out = append(out, toAPIKeyResponse(&keys[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) createAPIKey(w http.ResponseWriter, r *http.Request) {
	var req apiKeyRequest
	if !decode(w, r, &req) {
		return
	}
	p, _ := domain.PrincipalFrom(r.Context())
	key, secret, err := h.APIKeys.Create(r.Context(), req.Name, p.Email, req.ParticipantID)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	// the only time the key itself is ever returned
	writeJSON(w, http.StatusCreated, struct {
		apiKeyResponse
		Secret string `json:"secret"`
	}{toAPIKeyResponse(key), secret})
}

func (h *Handler) revokeAPIKey(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.APIKeys.Revoke(r.Context(), id); err != nil {
		writeError(w, h.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
