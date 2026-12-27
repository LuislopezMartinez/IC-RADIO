package main

import (
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

const (
	rfCleanupLearnTime = 3 * time.Second
	rfCleanupMinFrames = 12
	rfCleanupMinExcess = 10
	rfCleanupMaxCut    = 24
)

type rfCleanup struct {
	enabled, learned bool
	firstAt, lastAt  time.Time
	low, high        int64
	mode             byte
	frames           int
	hits, excess     [civ.Samples]int
	cuts             [civ.Samples]byte
}

// observe uses each received sweep once. A change of grid or a gap during
// learning starts a new sample set so the same bin always means the same RF.
func (c *rfCleanup) observe(sweep civ.Sweep) bool {
	if !c.enabled || c.learned || sweep.At.IsZero() || !sweep.At.After(c.lastAt) || sweep.Low >= sweep.High {
		return false
	}
	if c.low != sweep.Low || c.high != sweep.High || c.mode != sweep.Mode || sweep.At.Sub(c.lastAt) >= 2*time.Second {
		*c = rfCleanup{enabled: true, low: sweep.Low, high: sweep.High, mode: sweep.Mode, firstAt: sweep.At}
	}
	c.lastAt = sweep.At
	c.frames++
	for i := 3; i < len(sweep.Levels)-3; i++ {
		// Compare both sides of the feature to reject broad signals and
		// slopes. CI-V scope levels use two steps per displayed dB.
		shoulder := max(sweep.Levels[i-3], sweep.Levels[i-2], sweep.Levels[i+2], sweep.Levels[i+3])
		excess := int(sweep.Levels[i]) - int(shoulder)
		if excess >= rfCleanupMinExcess {
			c.hits[i]++
			c.excess[i] += excess
		}
	}
	if c.frames < rfCleanupMinFrames || sweep.At.Sub(c.firstAt) < rfCleanupLearnTime {
		return false
	}
	for i, hits := range c.hits {
		if hits*10 >= c.frames*9 {
			c.cuts[i] = byte(min(rfCleanupMaxCut, c.excess[i]/hits))
		}
	}
	c.learned = true
	return true
}

func (c *rfCleanup) correct(sweep civ.Sweep, peaks [civ.Samples]byte) (civ.Sweep, [civ.Samples]byte) {
	if !c.enabled || !c.learned || sweep.Low >= sweep.High || sweep.High < c.low || sweep.Low > c.high {
		return sweep, peaks
	}
	const intervals = int64(civ.Samples - 1)
	width := sweep.High - sweep.Low
	var mapped [civ.Samples]byte
	for i, cut := range c.cuts {
		if cut == 0 {
			continue
		}
		// Express the learned bin's absolute frequency relative to the
		// current sweep, scaled by the number of grid intervals.
		offset := (c.low-sweep.Low)*intervals + int64(i)*(c.high-c.low)
		if offset < 0 || offset > width*intervals {
			continue
		}
		index := (offset + width/2) / width
		mapped[index] = max(mapped[index], cut)
	}
	for i, cut := range mapped {
		sweep.Levels[i] -= min(sweep.Levels[i], cut)
		peaks[i] -= min(peaks[i], cut)
	}
	return sweep, peaks
}
