package services

import (
	"sync"
	"time"
)

// ---------------------------------------------------------------------------
// Health: a model that keeps failing is rested instead of being tried first every time.
// ---------------------------------------------------------------------------

const (
	failuresBeforeRest = 3
	restBase           = 60 * time.Second
	restMax            = 10 * time.Minute
)

type modelState struct {
	failures int
	restTill time.Time
}

// ModelHealth remembers recent failures per model, in memory. A second backend
// instance would keep its own; that is acceptable until the backend is scaled out.
type ModelHealth struct {
	mu     sync.Mutex
	models map[uint]*modelState
	now    func() time.Time
}

func NewModelHealth() *ModelHealth {
	return &ModelHealth{models: map[uint]*modelState{}, now: time.Now}
}

// Resting says whether the model is currently being rested.
func (h *ModelHealth) Resting(modelID uint) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.models[modelID]
	return state != nil && h.now().Before(state.restTill)
}

// Success clears the model's failures.
func (h *ModelHealth) Success(modelID uint) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.models, modelID)
}

// Failure counts a failure that says the model is unavailable (not one that says the
// request was bad). After a few in a row the model rests, for longer each time.
func (h *ModelHealth) Failure(modelID uint) {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.models[modelID]
	if state == nil {
		state = &modelState{}
		h.models[modelID] = state
	}
	state.failures++
	if state.failures >= failuresBeforeRest {
		rest := restBase
		for i := failuresBeforeRest; i < state.failures && rest < restMax; i++ {
			rest *= 2
		}
		if rest > restMax {
			rest = restMax
		}
		state.restTill = h.now().Add(rest)
	}
}
