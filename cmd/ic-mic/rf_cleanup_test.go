package main

import (
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

func TestRFCleanupLearnsPersistentNarrowPeaksAndTracksFrequency(t *testing.T) {
	const tone, transient = 100, 200
	start := time.Unix(100, 0)
	sweep := civ.Sweep{Low: 14_000_000, High: 14_047_400}
	for i := range sweep.Levels {
		sweep.Levels[i] = 30
	}
	sweep.Levels[tone] = 70
	for i := 300; i <= 306; i++ {
		sweep.Levels[i] = 75
	}
	cleanup := rfCleanup{enabled: true}
	for frame := 0; frame <= 12; frame++ {
		sweep.At = start.Add(time.Duration(frame) * 250 * time.Millisecond)
		sweep.Levels[transient] = 30
		if frame < 5 {
			sweep.Levels[transient] = 80
		}
		if complete := cleanup.observe(sweep); complete != (frame == 12) {
			t.Fatalf("frame %d completed = %v", frame, complete)
		}
		if cleanup.observe(sweep) || cleanup.frames != frame+1 {
			t.Fatal("duplicate sweep counted as a new frame")
		}
	}
	if cleanup.cuts[tone] != rfCleanupMaxCut || cleanup.cuts[transient] != 0 {
		t.Fatal("persistent and transient peaks were not distinguished")
	}
	for i := 300; i <= 306; i++ {
		if cleanup.cuts[i] != 0 {
			t.Fatalf("broad signal classified as interference at bin %d", i)
		}
	}

	sweep.Low += 2_000
	sweep.High += 2_000
	sweep.Levels[tone], sweep.Levels[tone-20] = 30, 70
	peaks := sweep.Levels
	peaks[tone-20] = 90
	corrected, correctedPeaks := cleanup.correct(sweep, peaks)
	if corrected.Levels[tone-20] != 70-rfCleanupMaxCut || correctedPeaks[tone-20] != 90-rfCleanupMaxCut ||
		corrected.Levels[tone] != 30 || sweep.Levels[tone-20] != 70 {
		t.Fatal("correction did not follow absolute RF frequency or modified the source")
	}

	cleanup = rfCleanup{}
	if corrected, correctedPeaks := cleanup.correct(sweep, peaks); corrected != sweep || correctedPeaks != peaks {
		t.Fatal("disabled cleanup changed the displayed levels")
	}
}

func TestRFCleanupRestartsLearningWhenSweepGridChanges(t *testing.T) {
	cleanup := rfCleanup{enabled: true}
	sweep := civ.Sweep{Low: 14_000_000, High: 14_047_400, At: time.Unix(100, 0)}
	sweep.Levels[100] = 50
	cleanup.observe(sweep)
	sweep.At = sweep.At.Add(time.Second)
	sweep.Low += 100
	sweep.High += 100
	sweep.Levels[100] = 0
	cleanup.observe(sweep)
	if cleanup.frames != 1 || cleanup.hits[100] != 0 || !cleanup.firstAt.Equal(sweep.At) {
		t.Fatal("learning reused measurements from the previous sweep grid")
	}
}
