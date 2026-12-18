package icomlan

import (
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

type vfoObservation struct {
	selected, other int64
	identifiedAt    time.Time
}

// CI-V reports the selected and unselected frequencies without their A/B
// labels. After a confirmed selection, a reciprocal swap identifies the other VFO.
func (v *vfoObservation) swapped(state civ.State, now time.Time) bool {
	if !state.VFOKnown || !state.TXKnown || state.TX || state.VFOAt.After(state.FrequencyAt) ||
		now.Sub(state.FrequencyAt) > 300*time.Millisecond || state.Tuning.OtherVFOAt != now ||
		state.Frequency <= 0 || state.Tuning.OtherVFO <= 0 {
		return false
	}
	selected, other := state.Frequency, state.Tuning.OtherVFO
	swapped := v.identifiedAt == state.VFOAt && v.selected != v.other &&
		v.selected == other && v.other == selected
	*v = vfoObservation{selected, other, state.VFOAt}
	if swapped {
		v.identifiedAt = state.FrequencyAt
	}
	return swapped
}
