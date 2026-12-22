// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// ProblemContentType is the RFC 9457 media type.
const ProblemContentType = "application/problem+json"

// FieldIssue is one validation failure.
type FieldIssue struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Problem is an RFC 9457 problem document.
type Problem struct {
	Type     string       `json:"type"`
	Title    string       `json:"title"`
	Status   int          `json:"status"`
	Detail   string       `json:"detail,omitempty"`
	Instance string       `json:"instance,omitempty"`
	Code     string       `json:"code,omitempty"`
	Errors   []FieldIssue `json:"errors,omitempty"`
}

var titles = map[int]string{
	http.StatusBadRequest:          "Bad Request",
	http.StatusUnauthorized:        "Unauthorized",
	http.StatusForbidden:           "Forbidden",
	http.StatusNotFound:            "Not Found",
	http.StatusConflict:            "Conflict",
	http.StatusUnprocessableEntity: "Unprocessable Content",
	http.StatusTooManyRequests:     "Too Many Requests",
	http.StatusInternalServerError: "Internal Server Error",
	http.StatusServiceUnavailable:  "Service Unavailable",
}

func titleFor(status int) string {
	if t, ok := titles[status]; ok {
		return t
	}
	return http.StatusText(status)
}

// abortProblem writes a problem document and stops the handler chain.
func abortProblem(c *gin.Context, status int, code, detail string) {
	abortProblemWith(c, status, code, detail, nil)
}

func abortProblemWith(c *gin.Context, status int, code, detail string, issues []FieldIssue) {
	p := Problem{
		Type:     "about:blank",
		Title:    titleFor(status),
		Status:   status,
		Detail:   detail,
		Instance: c.Request.URL.Path,
		Code:     code,
		Errors:   issues,
	}
	c.Header("Content-Type", ProblemContentType)
	c.AbortWithStatusJSON(status, p)
}

func abortUnauthorized(c *gin.Context, code, detail string) {
	abortProblem(c, http.StatusUnauthorized, code, detail)
}
