package services

import (
	"sync"
	"time"
)

// ---------------------------------------------------------------------------
// Health: a model that keeps failing is rested instead of being tried first every time.
// ---------------------------------------------------------------------------

const (
	comboFailuresBeforeRest = 3
	comboRestBase           = 60 * time.Second
	comboRestMax            = 10 * time.Minute
)

type modelHealth struct {
	failures int
	restTill time.Time
}

// ComboHealth remembers recent failures per model, in memory. A second backend
// instance would keep its own; that is acceptable until the backend is scaled out.
type ComboHealth struct {
	mu     sync.Mutex
	models map[uint]*modelHealth
	now    func() time.Time
}

func NewComboHealth() *ComboHealth {
	return &ComboHealth{models: map[uint]*modelHealth{}, now: time.Now}
}

// Resting says whether the model is currently being rested.
func (h *ComboHealth) Resting(modelID uint) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.models[modelID]
	return state != nil && h.now().Before(state.restTill)
}

// Success clears the model's failures.
func (h *ComboHealth) Success(modelID uint) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.models, modelID)
}

// Failure counts a failure that says the model is unavailable (not one that says the
// request was bad). After a few in a row the model rests, for longer each time.
func (h *ComboHealth) Failure(modelID uint) {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.models[modelID]
	if state == nil {
		state = &modelHealth{}
		h.models[modelID] = state
	}
	state.failures++
	if state.failures >= comboFailuresBeforeRest {
		rest := comboRestBase
		for i := comboFailuresBeforeRest; i < state.failures && rest < comboRestMax; i++ {
			rest *= 2
		}
		if rest > comboRestMax {
			rest = comboRestMax
		}
		state.restTill = h.now().Add(rest)
	}
}
