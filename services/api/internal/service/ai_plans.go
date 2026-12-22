// SPDX-License-Identifier: AGPL-3.0-or-later

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/fitos-app/fitos/services/api/internal/domain/analytics"
	"github.com/fitos-app/fitos/services/api/internal/platform/ids"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// ---------------------------------------------------------------- proposals

// Proposals lists plan drafts, newest first. Pass status "" for all.
func (a *AIService) Proposals(ctx context.Context, userID, status string) ([]store.AIPlanProposal, error) {
	if !a.cfg.AIEnabled {
		return nil, ErrAIDisabled
	}
	if status != "" && status != "draft" && status != "approved" && status != "discarded" {
		return nil, validation("status", "status must be draft, approved or discarded")
	}
	return a.store.ListAIPlanProposals(ctx, userID, status, 30)
}

// ApproveProposal is the only path from a proposal to a real plan, and it exists
// because a human called it. The model cannot reach this code.
//
// A draft can contain gym days, running days, or both: gym days become a routine,
// running days become labelled calendar pins, because a run is not an exercise.
func (a *AIService) ApproveProposal(ctx context.Context, userID, proposalID string) (store.Routine, store.AIPlanProposal, error) {
	if !a.cfg.AIEnabled {
		return store.Routine{}, store.AIPlanProposal{}, ErrAIDisabled
	}

	proposal, err := a.store.GetAIPlanProposal(ctx, userID, proposalID)
	if err != nil {
		return store.Routine{}, store.AIPlanProposal{}, err
	}
	if proposal.Status != "draft" {
		return store.Routine{}, store.AIPlanProposal{}, ErrProposalDecided
	}

	var draft PlanDraft
	if err := json.Unmarshal(proposal.Plan, &draft); err != nil {
		return store.Routine{}, store.AIPlanProposal{}, fmt.Errorf("service: decode plan draft: %w", err)
	}

	var routine store.Routine
	if len(draft.Days) > 0 {
		routine, err = a.store.CreateRoutine(ctx, userID, ids.New(), routineInputFromDraft(draft))
		if err != nil {
			return store.Routine{}, store.AIPlanProposal{}, err
		}
	}

	// Running days are calendar pins for the coming week.
	if len(draft.Runs) > 0 {
		settingsRow, err := a.store.Settings(ctx, userID)
		if err != nil {
			return store.Routine{}, store.AIPlanProposal{}, err
		}
		_, today := a.localToday(settingsRow)
		for _, run := range draft.Runs {
			date := nextWeekday(today, run.Weekday).Format("2006-01-02")
			if err := a.store.SetOverride(ctx, userID, date, "run", nil, nil, run.Label()); err != nil {
				return store.Routine{}, store.AIPlanProposal{}, err
			}
		}
	}

	var routineID *string
	if routine.ID != "" {
		id := routine.ID
		routineID = &id
	}

	decided, err := a.store.DecideAIPlanProposal(ctx, userID, proposalID, "approved", routineID)
	if err != nil {
		// Lost a race with another approval: undo the routine so the athlete is
		// not left with two copies of the same plan.
		if routine.ID != "" {
			if archiveErr := a.store.ArchiveRoutine(ctx, userID, routine.ID); archiveErr != nil {
				a.log.Error("could not archive duplicate routine", "routine_id", routine.ID, "error", archiveErr)
			}
		}
		if errors.Is(err, store.ErrNotFound) {
			return store.Routine{}, store.AIPlanProposal{}, ErrProposalDecided
		}
		return store.Routine{}, store.AIPlanProposal{}, err
	}
	return routine, decided, nil
}

// DiscardProposal declines a draft. Nothing else changes.
func (a *AIService) DiscardProposal(ctx context.Context, userID, proposalID string) (store.AIPlanProposal, error) {
	if !a.cfg.AIEnabled {
		return store.AIPlanProposal{}, ErrAIDisabled
	}
	proposal, err := a.store.DecideAIPlanProposal(ctx, userID, proposalID, "discarded", nil)
	if errors.Is(err, store.ErrNotFound) {
		return store.AIPlanProposal{}, ErrProposalDecided
	}
	return proposal, err
}

// routineInputFromDraft maps a validated draft onto the routine shape.
func routineInputFromDraft(draft PlanDraft) store.RoutineInput {
	input := store.RoutineInput{Name: draft.Name}
	if goal := strings.TrimSpace(draft.Goal); goal != "" {
		input.Goal = &goal
	}

	for dayIndex, day := range draft.Days {
		dayInput := store.RoutineDayInput{Position: dayIndex, Name: day.Name}
		for position, exercise := range day.Exercises {
			sets := exercise.Sets
			repsMin := exercise.RepsMin
			repsMax := exercise.RepsMax
			item := store.RoutineExerciseInput{
				ExerciseID:     exercise.ExerciseID,
				Position:       position,
				TargetSets:     &sets,
				TargetRepsMin:  &repsMin,
				TargetRepsMax:  &repsMax,
				TargetWeightKg: exercise.WeightKg,
				RestSeconds:    exercise.RestSeconds,
			}
			if note := strings.TrimSpace(exercise.Notes); note != "" {
				item.Notes = &note
			}
			dayInput.Exercises = append(dayInput.Exercises, item)
		}
		input.Days = append(input.Days, dayInput)
	}
	return input
}

// ---------------------------------------------------------------- goals

// GoalInput is the writable goal shape.
type GoalInput struct {
	Kind        string   `json:"kind"`
	Title       string   `json:"title"`
	TargetValue *float64 `json:"target_value"`
	TargetUnit  *string  `json:"target_unit"`
	TargetDate  *string  `json:"target_date"`
	Notes       *string  `json:"notes"`
}

var goalKinds = map[string]struct{}{
	"strength": {}, "endurance": {}, "bodyweight": {}, "consistency": {}, "recovery": {},
}

// Goals lists the athlete's active goals.
func (a *AIService) Goals(ctx context.Context, userID string) ([]store.Goal, error) {
	return a.store.ListGoals(ctx, userID)
}

// CreateGoal stores a goal. Only the athlete can do this; the model cannot.
func (a *AIService) CreateGoal(ctx context.Context, userID string, in GoalInput) (store.Goal, error) {
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if _, ok := goalKinds[kind]; !ok {
		return store.Goal{}, validation("kind", "kind must be strength, endurance, bodyweight, consistency or recovery")
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return store.Goal{}, validation("title", "give the goal a title")
	}
	if len([]rune(title)) > 120 {
		return store.Goal{}, validation("title", "keep the title under 120 characters")
	}

	goal := store.Goal{Kind: kind, Title: title, TargetValue: in.TargetValue}
	if in.TargetUnit != nil {
		unit := strings.TrimSpace(*in.TargetUnit)
		if len(unit) > 20 {
			return store.Goal{}, validation("target_unit", "keep the unit under 20 characters")
		}
		if unit != "" {
			goal.TargetUnit = &unit
		}
	}
	if in.TargetDate != nil && strings.TrimSpace(*in.TargetDate) != "" {
		parsed, ok := analytics.ParseDate(strings.TrimSpace(*in.TargetDate))
		if !ok {
			return store.Goal{}, validation("target_date", "use YYYY-MM-DD")
		}
		goal.TargetDate = &parsed
	}
	if in.Notes != nil {
		notes := strings.TrimSpace(*in.Notes)
		if len([]rune(notes)) > 500 {
			return store.Goal{}, validation("notes", "keep notes under 500 characters")
		}
		if notes != "" {
			goal.Notes = &notes
		}
	}
	if in.TargetValue != nil && (*in.TargetValue < -100000 || *in.TargetValue > 100000) {
		return store.Goal{}, validation("target_value", "that value is out of range")
	}

	return a.store.CreateGoal(ctx, userID, ids.New(), goal)
}

// DeleteGoal removes a goal.
func (a *AIService) DeleteGoal(ctx context.Context, userID, goalID string) error {
	return a.store.DeleteGoal(ctx, userID, goalID)
}
