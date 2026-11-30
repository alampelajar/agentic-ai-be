package services

import (
	"sort"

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

// RestingUntil is when the model's rest ends, or the zero time when it is not resting.
func (h *ComboHealth) RestingUntil(modelID uint) time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.models[modelID]
	if state == nil || !h.now().Before(state.restTill) {
		return time.Time{}
	}
	return state.restTill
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

// ---------------------------------------------------------------------------
// Order: which model to try first, and in what order the rest follow.
// ---------------------------------------------------------------------------

// RoundRobin hands out the next start position per combo.
type RoundRobin struct {
	mu       sync.Mutex
	counters map[uint]uint64
}

func NewRoundRobin() *RoundRobin { return &RoundRobin{counters: map[uint]uint64{}} }

func (r *RoundRobin) next(comboID uint) uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := r.counters[comboID]
	r.counters[comboID] = n + 1
	return n
}

// ---------------------------------------------------------------------------
// Sticky: one task keeps the model that answered it.
// ---------------------------------------------------------------------------

type stickyKey struct{ user, combo, task uint }

type stickyEntry struct {
	model uint
	at    time.Time
}

// StickyChoices remembers, per user, combo and task, which model answered last, so a
// round-robin combo does not change model in the middle of one conversation.
type StickyChoices struct {
	mu      sync.Mutex
	entries map[stickyKey]stickyEntry
	ttl     time.Duration
	max     int
	now     func() time.Time
}

func NewStickyChoices() *StickyChoices {
	return &StickyChoices{entries: map[stickyKey]stickyEntry{}, ttl: 6 * time.Hour, max: 2000, now: time.Now}
}

// Get returns the model chosen for the task, if one was chosen recently.
func (c *StickyChoices) Get(userID, comboID, taskID uint) (uint, bool) {
	if taskID == 0 {
		return 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[stickyKey{userID, comboID, taskID}]
	if !ok || c.now().Sub(entry.at) > c.ttl {
		return 0, false
	}
	return entry.model, true
}

// Set records the model that answered the task.
func (c *StickyChoices) Set(userID, comboID, taskID, modelID uint) {
	if taskID == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if len(c.entries) >= c.max {
		for key, entry := range c.entries {
			if now.Sub(entry.at) > c.ttl {
				delete(c.entries, key)
			}
		}
		// Still full of recent tasks: forget the oldest quarter.
		if len(c.entries) >= c.max {
			type aged struct {
				key stickyKey
				at  time.Time
			}
			all := make([]aged, 0, len(c.entries))
			for key, entry := range c.entries {
				all = append(all, aged{key, entry.at})
			}
			sort.Slice(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
			for _, item := range all[:len(all)/4+1] {
				delete(c.entries, item.key)
			}
		}
	}
	c.entries[stickyKey{userID, comboID, taskID}] = stickyEntry{model: modelID, at: now}
}

// ---------------------------------------------------------------------------
// Run
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Pipeline: every model works on the request one after the other.
// ---------------------------------------------------------------------------
