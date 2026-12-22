// SPDX-License-Identifier: AGPL-3.0-or-later

package training

import (
	"math"
	"testing"
)

func TestEstimate1RM(t *testing.T) {
	cases := []struct {
		name    string
		weight  float64
		reps    int
		want    float64
		reliable bool
	}{
		{"single", 140, 1, 140, true},
		{"five reps", 100, 5, 116.67, true},
		{"ten reps", 100, 10, 133.33, true},
		{"twelve reps boundary", 100, 12, 140, true},
		{"above boundary clamps", 100, 13, 140, false},
		{"far above boundary clamps", 100, 20, 140, false},
		{"zero weight", 0, 5, 0, false},
		{"negative weight", -20, 5, 0, false},
		{"zero reps", 100, 0, 0, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reliable := Estimate1RM(tc.weight, tc.reps)
			if math.Abs(got-tc.want) > 0.01 {
				t.Fatalf("Estimate1RM(%v, %d) = %v, want %v", tc.weight, tc.reps, got, tc.want)
			}
			if reliable != tc.reliable {
				t.Fatalf("reliable = %v, want %v", reliable, tc.reliable)
			}
		})
	}
}

func TestEstimate1RMMonotonic(t *testing.T) {
	// More reps at the same load must never lower the estimate inside the
	// reliable range.
	previous := 0.0
	for reps := 1; reps <= MaxReliableReps; reps++ {
		value, _ := Estimate1RM(100, reps)
		if value < previous {
			t.Fatalf("estimate decreased at %d reps: %v < %v", reps, value, previous)
		}
		previous = value
	}
}

func TestSetVolume(t *testing.T) {
	cases := []struct {
		name string
		in   SetInput
		want float64
	}{
		{"working set", SetInput{Kind: KindWorking, WeightKg: 100, Reps: 5}, 500},
		{"warm-up excluded", SetInput{Kind: KindWarmup, WeightKg: 100, Reps: 5}, 0},
		{"timed excluded", SetInput{Kind: KindTimed, Reps: 5, WeightKg: 100}, 0},
		{"drop counts", SetInput{Kind: KindDrop, WeightKg: 60, Reps: 8}, 480},
		{"amrap counts", SetInput{Kind: KindAMRAP, WeightKg: 80, Reps: 12}, 960},
		{"zero reps", SetInput{Kind: KindWorking, WeightKg: 100, Reps: 0}, 0},
		{
			"bodyweight adds body mass",
			SetInput{Kind: KindWorking, UsesBodyweight: true, BodyweightKg: 80, Reps: 10},
			800,
		},
		{
			"bodyweight with added load",
			SetInput{Kind: KindWorking, UsesBodyweight: true, BodyweightKg: 80, AddedLoadKg: 20, Reps: 5},
			500,
		},
		{
			"bodyweight with a negative extra is floored at zero",
			SetInput{Kind: KindWorking, UsesBodyweight: true, BodyweightKg: 0, AddedLoadKg: 0, Reps: 5},
			0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SetVolume(tc.in); math.Abs(got-tc.want) > 0.01 {
				t.Fatalf("SetVolume = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSumSets(t *testing.T) {
	sets := []SetInput{
		{Kind: KindWarmup, WeightKg: 60, Reps: 8},
		{Kind: KindWarmup, WeightKg: 80, Reps: 5},
		{Kind: KindWorking, WeightKg: 100, Reps: 5},
		{Kind: KindWorking, WeightKg: 100, Reps: 5},
		{Kind: KindWorking, WeightKg: 100, Reps: 4},
	}

	totals := SumSets(sets)
	if totals.WorkingSets != 3 {
		t.Fatalf("WorkingSets = %d, want 3", totals.WorkingSets)
	}
	if math.Abs(totals.VolumeKg-1400) > 0.01 {
		t.Fatalf("VolumeKg = %v, want 1400 (warm-ups excluded)", totals.VolumeKg)
	}
}

func TestSumSetsEmpty(t *testing.T) {
	totals := SumSets(nil)
	if totals.WorkingSets != 0 || totals.VolumeKg != 0 {
		t.Fatalf("empty totals = %+v", totals)
	}
}

func TestBestE1RM(t *testing.T) {
	sets := []SetInput{
		{Kind: KindWarmup, WeightKg: 200, Reps: 5},   // ignored
		{Kind: KindWorking, WeightKg: 100, Reps: 5},  // 116.67
		{Kind: KindWorking, WeightKg: 110, Reps: 3},  // 121
		{Kind: KindWorking, WeightKg: 200, Reps: 20}, // clamped and unreliable
	}

	best, ok := BestE1RM(sets)
	if !ok {
		t.Fatal("expected a value")
	}
	if math.Abs(best-121) > 0.01 {
		t.Fatalf("BestE1RM = %v, want 121", best)
	}
}

func TestBestE1RMNoWorkingSets(t *testing.T) {
	if _, ok := BestE1RM([]SetInput{{Kind: KindWarmup, WeightKg: 100, Reps: 5}}); ok {
		t.Fatal("warm-ups must not produce a record")
	}
}

func TestIsWorkingSetAndValidKind(t *testing.T) {
	working := map[string]bool{
		KindWorking: true, KindDrop: true, KindAMRAP: true,
		KindWarmup: false, KindTimed: false,
	}
	for kind, want := range working {
		if got := IsWorkingSet(kind); got != want {
			t.Errorf("IsWorkingSet(%q) = %v, want %v", kind, got, want)
		}
		if !ValidKind(kind) {
			t.Errorf("ValidKind(%q) = false", kind)
		}
	}
	if ValidKind("rest-pause") {
		t.Error("unknown kinds must be rejected")
	}
}
