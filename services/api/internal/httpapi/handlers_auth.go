// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/service"
)

type registerRequest struct {
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Password    string `json:"password"`
	InviteCode  string `json:"invite_code"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (h *Handlers) register(c *gin.Context) {
	var req registerRequest
	if !bindJSON(c, &req) {
		return
	}

	res, err := h.auth.Register(c.Request.Context(), service.RegisterInput{
		Email:       req.Email,
		DisplayName: req.DisplayName,
		Password:    req.Password,
		InviteCode:  req.InviteCode,
	}, h.requestMeta(c))
	if err != nil {
		h.fail(c, err)
		return
	}

	h.setSessionCookies(c, res)
	c.JSON(http.StatusCreated, gin.H{"user": toUserDTO(res.User)})
}

func (h *Handlers) login(c *gin.Context) {
	var req loginRequest
	if !bindJSON(c, &req) {
		return
	}

	res, err := h.auth.Login(c.Request.Context(), service.LoginInput{
		Email:    req.Email,
		Password: req.Password,
	}, h.requestMeta(c))
	if err != nil {
		h.fail(c, err)
		return
	}

	h.setSessionCookies(c, res)
	c.JSON(http.StatusOK, gin.H{"user": toUserDTO(res.User)})
}

func (h *Handlers) logout(c *gin.Context) {
	raw, _ := c.Cookie(h.cfg.CookieName)
	if raw != "" {
		if err := h.auth.Logout(c.Request.Context(), raw, h.requestMeta(c)); err != nil {
			h.fail(c, err)
			return
		}
	}
	h.clearSessionCookies(c)
	c.Status(http.StatusNoContent)
}

func (h *Handlers) logoutAll(c *gin.Context) {
	u, ok := CurrentUser(c)
	if !ok {
		abortUnauthorized(c, "authentication_required", "sign in to continue")
		return
	}
	if _, err := h.auth.LogoutAll(c.Request.Context(), u.ID, h.requestMeta(c)); err != nil {
		h.fail(c, err)
		return
	}
	h.clearSessionCookies(c)
	c.Status(http.StatusNoContent)
}
