// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// Handlers for the AI layer. They stay thin: bind, call the service, render. All
// validation and every provider interaction lives in service.AIService.

// aiReportDTO renders a stored date as the `format: date` the contract promises,
// not the RFC 3339 timestamp Go would otherwise emit for a time.Time.
type aiReportDTO struct {
	store.AIReport
	PeriodStart string `json:"period_start"`
	PeriodEnd   string `json:"period_end"`
}

func newAIReportDTO(report store.AIReport) aiReportDTO {
	return aiReportDTO{
		AIReport:    report,
		PeriodStart: report.PeriodStart.Format("2006-01-02"),
		PeriodEnd:   report.PeriodEnd.Format("2006-01-02"),
	}
}

func newAIReportDTOs(reports []store.AIReport) []aiReportDTO {
	out := make([]aiReportDTO, 0, len(reports))
	for _, report := range reports {
		out = append(out, newAIReportDTO(report))
	}
	return out
}

// goalDTO does the same for an optional target date.
type goalDTO struct {
	store.Goal
	TargetDate *string `json:"target_date"`
}

func newGoalDTO(goal store.Goal) goalDTO {
	out := goalDTO{Goal: goal}
	if goal.TargetDate != nil {
		formatted := goal.TargetDate.Format("2006-01-02")
		out.TargetDate = &formatted
	}
	return out
}

func newGoalDTOs(goals []store.Goal) []goalDTO {
	out := make([]goalDTO, 0, len(goals))
	for _, goal := range goals {
		out = append(out, newGoalDTO(goal))
	}
	return out
}

func (h *Handlers) aiOverview(c *gin.Context) {
	u := mustUser(c)

	overview, err := h.ai.Overview(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, overview)
}

func (h *Handlers) aiConfigure(c *gin.Context) {
	u := mustUser(c)

	var in service.AIConfigInput
	if !bindJSON(c, &in) {
		return
	}

	settings, err := h.ai.Configure(c.Request.Context(), u.ID, in)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, settings)
}

func (h *Handlers) aiRecheck(c *gin.Context) {
	u := mustUser(c)

	settings, err := h.ai.Recheck(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, settings)
}

func (h *Handlers) aiDisconnect(c *gin.Context) {
	u := mustUser(c)

	if err := h.ai.Disconnect(c.Request.Context(), u.ID); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ---------------------------------------------------------------- chat

func (h *Handlers) aiConversations(c *gin.Context) {
	u := mustUser(c)

	conversations, err := h.ai.Conversations(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"conversations": conversations, "count": len(conversations)})
}

func (h *Handlers) aiStartConversation(c *gin.Context) {
	u := mustUser(c)

	var req struct {
		Message string `json:"message"`
	}
	if !bindJSON(c, &req) {
		return
	}

	out, err := h.ai.Chat(c.Request.Context(), u.ID, service.ChatInput{Message: req.Message})
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Handlers) aiMessages(c *gin.Context) {
	u := mustUser(c)

	messages, err := h.ai.Messages(c.Request.Context(), u.ID, c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"messages": messages, "count": len(messages)})
}

func (h *Handlers) aiSendMessage(c *gin.Context) {
	u := mustUser(c)

	var req struct {
		Message string `json:"message"`
	}
	if !bindJSON(c, &req) {
		return
	}

	out, err := h.ai.Chat(c.Request.Context(), u.ID, service.ChatInput{
		ConversationID: c.Param("id"),
		Message:        req.Message,
	})
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) aiDeleteConversation(c *gin.Context) {
	u := mustUser(c)

	if err := h.ai.DeleteConversation(c.Request.Context(), u.ID, c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ---------------------------------------------------------------- reports

func (h *Handlers) aiReports(c *gin.Context) {
	u := mustUser(c)

	reports, err := h.ai.Reports(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"reports": newAIReportDTOs(reports), "count": len(reports)})
}

func (h *Handlers) aiReport(c *gin.Context) {
	u := mustUser(c)

	report, err := h.ai.Report(c.Request.Context(), u.ID, c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, newAIReportDTO(report))
}

func (h *Handlers) aiGenerateReport(c *gin.Context) {
	u := mustUser(c)

	var req struct {
		Period string `json:"period"`
	}
	if !bindJSON(c, &req) {
		return
	}

	report, err := h.ai.GenerateReport(c.Request.Context(), u.ID, req.Period)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, newAIReportDTO(report))
}

// ---------------------------------------------------------------- proposals

func (h *Handlers) aiProposals(c *gin.Context) {
	u := mustUser(c)

	proposals, err := h.ai.Proposals(c.Request.Context(), u.ID, c.Query("status"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"proposals": proposals, "count": len(proposals)})
}

func (h *Handlers) aiApproveProposal(c *gin.Context) {
	u := mustUser(c)

	routine, proposal, err := h.ai.ApproveProposal(c.Request.Context(), u.ID, c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	// A running-only plan creates no routine, so the field is null rather than a
	// zero-valued object.
	var routineOut *store.Routine
	if routine.ID != "" {
		routineOut = &routine
	}
	c.JSON(http.StatusCreated, gin.H{"proposal": proposal, "routine": routineOut})
}

func (h *Handlers) aiDiscardProposal(c *gin.Context) {
	u := mustUser(c)

	proposal, err := h.ai.DiscardProposal(c.Request.Context(), u.ID, c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, proposal)
}

// ---------------------------------------------------------------- goals

func (h *Handlers) listGoals(c *gin.Context) {
	u := mustUser(c)

	goals, err := h.ai.Goals(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"goals": newGoalDTOs(goals), "count": len(goals)})
}

func (h *Handlers) createGoal(c *gin.Context) {
	u := mustUser(c)

	var in service.GoalInput
	if !bindJSON(c, &in) {
		return
	}

	goal, err := h.ai.CreateGoal(c.Request.Context(), u.ID, in)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, newGoalDTO(goal))
}

func (h *Handlers) deleteGoal(c *gin.Context) {
	u := mustUser(c)

	if err := h.ai.DeleteGoal(c.Request.Context(), u.ID, c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
