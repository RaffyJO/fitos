// SPDX-License-Identifier: AGPL-3.0-or-later

package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/crypto/token"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// API token scopes. Read covers GET; write covers every other method. Two
// scopes are deliberately enough: an agent either only reads the athlete's data
// or it may also log things for them.
const (
	ScopeRead  = "read"
	ScopeWrite = "write"
)

const (
	// apiTokenPrefix makes a leaked token recognisable to a secret scanner and to
	// a human reading a log line.
	apiTokenPrefix = "fitos_"
	// maxAPITokens per account. Unlimited tokens are unlimited blast radius.
	maxAPITokens = 20
)

// APITokenInput creates a token.
type APITokenInput struct {
	Name          string   `json:"name"`
	Scopes        []string `json:"scopes"`
	ExpiresInDays int      `json:"expires_in_days"`
}

// CreatedAPIToken is returned once, at creation, with the clear token. Every
// later read of the same token returns only its last four characters.
type CreatedAPIToken struct {
	store.APIToken
	Token string `json:"token"`
}

// CreateAPIToken mints a token for the account.
func (a *Auth) CreateAPIToken(ctx context.Context, userID string, in APITokenInput) (CreatedAPIToken, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return CreatedAPIToken{}, validation("name", "give the token a name, e.g. the agent using it")
	}
	if len([]rune(name)) > 60 {
		return CreatedAPIToken{}, validation("name", "keep the name under 60 characters")
	}

	scopes, err := normaliseScopes(in.Scopes)
	if err != nil {
		return CreatedAPIToken{}, err
	}

	var expiresAt *time.Time
	if in.ExpiresInDays != 0 {
		if in.ExpiresInDays < 1 || in.ExpiresInDays > 365 {
			return CreatedAPIToken{}, validation("expires_in_days", "choose between 1 and 365 days, or leave it empty for no expiry")
		}
		when := a.now().UTC().AddDate(0, 0, in.ExpiresInDays)
		expiresAt = &when
	}

	active, err := a.store.CountActiveAPITokens(ctx, userID)
	if err != nil {
		return CreatedAPIToken{}, err
	}
	if active >= maxAPITokens {
		return CreatedAPIToken{}, validation("name", "this account already has the maximum number of active tokens; revoke one first")
	}

	random, err := token.RandomHex(24)
	if err != nil {
		return CreatedAPIToken{}, fmt.Errorf("service: generate api token: %w", err)
	}
	plain := apiTokenPrefix + random

	created, err := a.store.CreateAPIToken(ctx, userID, name, token.Hash(plain), lastFour(plain), scopes, expiresAt)
	if err != nil {
		return CreatedAPIToken{}, err
	}
	return CreatedAPIToken{APIToken: created, Token: plain}, nil
}

// ListAPITokens returns the account's tokens without any secret material.
func (a *Auth) ListAPITokens(ctx context.Context, userID string) ([]store.APIToken, error) {
	return a.store.ListAPITokens(ctx, userID)
}

// RevokeAPIToken disables a token immediately.
func (a *Auth) RevokeAPIToken(ctx context.Context, userID, id string) error {
	return a.store.RevokeAPIToken(ctx, userID, id)
}

// normaliseScopes validates and sorts the requested scopes, defaulting to read.
func normaliseScopes(requested []string) ([]string, error) {
	if len(requested) == 0 {
		return []string{ScopeRead}, nil
	}

	seen := map[string]struct{}{}
	for _, scope := range requested {
		switch strings.ToLower(strings.TrimSpace(scope)) {
		case ScopeRead:
			seen[ScopeRead] = struct{}{}
		case ScopeWrite:
			// Write implies read: an agent that may log a session can obviously
			// read one, and a token that could write but not read would be a trap.
			seen[ScopeWrite] = struct{}{}
			seen[ScopeRead] = struct{}{}
		default:
			return nil, validation("scopes", "scopes must be read or write")
		}
	}

	out := make([]string, 0, len(seen))
	for scope := range seen {
		out = append(out, scope)
	}
	sort.Strings(out)
	return out, nil
}

// ErrAPITokenInvalid is returned by the middleware path.
var ErrAPITokenInvalid = errors.New("service: api token is not valid")
