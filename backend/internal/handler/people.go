package handler

import (
	"net/http"

	"moneyball/backend/internal/domain"
)

// ---- participants ----

func (h *Handler) listParticipants(w http.ResponseWriter, r *http.Request) {
	out, err := h.Participants.List(r.Context())
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, out)
}

func (h *Handler) getParticipant(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	p, err := h.Participants.Get(r.Context(), id)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, p)
}

func (h *Handler) createParticipant(w http.ResponseWriter, r *http.Request) {
	var req participantRequest
	if !decode(w, r, &req) {
		return
	}
	p, err := h.Participants.Create(r.Context(), domain.ParticipantInput{Name: req.Name, Email: req.Email})
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (h *Handler) updateParticipant(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req participantRequest
	if !decode(w, r, &req) {
		return
	}
	p, err := h.Participants.Update(r.Context(), id, domain.ParticipantInput{Name: req.Name, Email: req.Email})
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, p)
}

func (h *Handler) deleteParticipant(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.Participants.Delete(r.Context(), id); err != nil {
		writeError(w, h.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- payment methods ----

func (h *Handler) listPaymentMethods(w http.ResponseWriter, r *http.Request) {
	activeOnly := r.URL.Query().Get("active") == "true"
	ms, err := h.PaymentMethods.List(r.Context(), activeOnly)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	out := make([]paymentMethodResponse, 0, len(ms))
	for i := range ms {
		out = append(out, toPaymentMethodResponse(&ms[i]))
	}
	writeJSON(w, 200, out)
}

func (h *Handler) getPaymentMethod(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	m, err := h.PaymentMethods.Get(r.Context(), id)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, toPaymentMethodResponse(m))
}

func (h *Handler) createPaymentMethod(w http.ResponseWriter, r *http.Request) {
	var req paymentMethodRequest
	if !decode(w, r, &req) {
		return
	}
	in, ve := req.toInput()
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	m, err := h.PaymentMethods.Create(r.Context(), in)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, toPaymentMethodResponse(m))
}

func (h *Handler) updatePaymentMethod(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req paymentMethodRequest
	if !decode(w, r, &req) {
		return
	}
	in, ve := req.toInput()
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	m, err := h.PaymentMethods.Update(r.Context(), id, in)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, toPaymentMethodResponse(m))
}

func (h *Handler) deletePaymentMethod(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.PaymentMethods.Delete(r.Context(), id); err != nil {
		writeError(w, h.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
