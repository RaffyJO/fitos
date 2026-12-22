// SPDX-License-Identifier: AGPL-3.0-or-later

// Package training holds the rules that decide what a number means: set volume,
// estimated one-rep max, and which sets count. Everything here is pure and
// tested, so the API, the charts and (later) the AI narrate the same arithmetic.
//
// Definitions live in docs/product-requirements.md §7.
package training

import "math"

// MaxReliableReps is the highest rep count for which the Epley estimate is
// reported as reliable. Above it the estimate is clamped and flagged.
const MaxReliableReps = 12

// clampedFactor is applied when reps exceed MaxReliableReps.
const clampedFactor = 1.4

// Set kinds.
const (
	KindWarmup  = "warmup"
	KindWorking = "working"
	KindDrop    = "drop"
	KindAMRAP   = "amrap"
	KindTimed   = "timed"
)

// IsWorkingSet reports whether a set kind counts as training volume.
// Warm-ups and timed holds do not (PRD §7.1).
func IsWorkingSet(kind string) bool {
	switch kind {
	case KindWorking, KindDrop, KindAMRAP:
		return true
	default:
		return false
	}
}

// ValidKind reports whether kind is a recognised set kind.
func ValidKind(kind string) bool {
	switch kind {
	case KindWarmup, KindWorking, KindDrop, KindAMRAP, KindTimed:
		return true
	default:
		return false
	}
}

// Estimate1RM returns the Epley estimate in kilograms and whether it is
// considered reliable.
//
//	e1rm = w * (1 + reps/30)   for 1 <= reps <= 12
//	e1rm = w * 1.4             for reps > 12  (clamped, unreliable)
//
// A single rep returns the load itself. Non-positive input returns (0, false).
func Estimate1RM(weightKg float64, reps int) (float64, bool) {
	if weightKg <= 0 || reps <= 0 {
		return 0, false
	}
	if reps == 1 {
		return round2(weightKg), true
	}
	if reps > MaxReliableReps {
		return round2(weightKg * clampedFactor), false
	}
	return round2(weightKg * (1 + float64(reps)/30)), true
}

// SetInput is the minimum a set needs to contribute to a total.
type SetInput struct {
	Kind           string
	WeightKg       float64
	AddedLoadKg    float64
	BodyweightKg   float64
	Reps           int
	UsesBodyweight bool
}

// EffectiveLoad is the load moved by one repetition, including bodyweight when
// the exercise is a bodyweight movement.
func EffectiveLoad(in SetInput) float64 {
	load := in.WeightKg
	if in.UsesBodyweight {
		load += in.BodyweightKg + in.AddedLoadKg
	}
	if load < 0 {
		return 0
	}
	return load
}

// SetVolume returns the volume load of one set: effective load x reps.
// Warm-up and timed sets contribute zero.
func SetVolume(in SetInput) float64 {
	if !IsWorkingSet(in.Kind) || in.Reps <= 0 {
		return 0
	}
	return round2(EffectiveLoad(in) * float64(in.Reps))
}

// SessionTotals is the aggregate a session stores.
type SessionTotals struct {
	VolumeKg    float64
	WorkingSets int
}

// SumSets totals a slice of sets.
func SumSets(sets []SetInput) SessionTotals {
	var total SessionTotals
	for _, s := range sets {
		if !IsWorkingSet(s.Kind) {
			continue
		}
		total.WorkingSets++
		total.VolumeKg += SetVolume(s)
	}
	total.VolumeKg = round2(total.VolumeKg)
	return total
}

// BestE1RM returns the highest reliable estimate among sets.
func BestE1RM(sets []SetInput) (float64, bool) {
	best := 0.0
	found := false
	for _, s := range sets {
		if !IsWorkingSet(s.Kind) {
			continue
		}
		value, reliable := Estimate1RM(EffectiveLoad(s), s.Reps)
		if !reliable {
			continue
		}
		if value > best {
			best = value
			found = true
		}
	}
	return best, found
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
