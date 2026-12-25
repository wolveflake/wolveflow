// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package ai_router

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMockProviderDecides(t *testing.T) {
	routes := []Route{
		{Name: "billing", Description: "Charges, invoices, refunds, payment methods and plan changes."},
		{Name: "technical", Description: "Errors, crashes, outages, login problems or a feature that stopped working."},
	}
	tests := map[string]struct {
		prompt       string
		defaultRoute string
		wantRoute    string
		wantReason   string
		wantError    bool
	}{
		"billing words": {
			prompt:     "I was charged twice on my last invoice, please refund one.",
			wantRoute:  "billing",
			wantReason: `[mock] the request mentions "charges", "invoices", "refunds", from the "billing" route`,
		},
		"technical words": {
			prompt:     "The dashboard crashes with an error every time I open it.",
			wantRoute:  "technical",
			wantReason: `[mock] the request mentions "errors", "crashes", from the "technical" route`,
		},
		"more matches win": {
			prompt:    "Login error after I changed my payment method.",
			wantRoute: "billing", // "payment", "methods", "changes" beat "errors", "login"
		},
		"tie goes to the first route": {
			prompt:    "a refund and a crash",
			wantRoute: "billing",
		},
		"nothing matches": {
			prompt:     "hello there",
			wantRoute:  ContinueRoute,
			wantReason: "[mock] no word from any route's name or description appears in the request",
		},
		"empty input applies the default route": {
			prompt:       "   ",
			defaultRoute: "technical",
			wantRoute:    "technical",
			wantError:    true,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			router := NewRouter(RouterConfig{Provider: "MOCK", Routes: routes, DefaultRoute: tc.defaultRoute})
			decision := router.Decide(context.Background(), RouterInput{Prompt: tc.prompt})

			assert.Equal(t, tc.wantRoute, decision.Route)
			assert.Equal(t, ProviderMock, decision.Provider)
			assert.Equal(t, MockModel, decision.Model)
			if tc.wantReason != "" {
				assert.Equal(t, tc.wantReason, decision.Reason)
			}
			if !tc.wantError {
				assert.Empty(t, decision.Error)
				assert.True(t, strings.HasPrefix(decision.Reason, "[mock] "), "mock reasons must say they are mock: %q", decision.Reason)
			}
		})
	}
}

func TestMockProviderNeedsNoAPIKeyAndIsDeterministic(t *testing.T) {
	router := NewRouter(RouterConfig{
		Provider: ProviderMock,
		Routes:   []Route{{Name: "billing", Description: "invoices"}, {Name: "technical", Description: "invoices"}},
	})
	first := router.Decide(context.Background(), RouterInput{Prompt: "where is my invoice"})
	for i := 0; i < 20; i++ {
		assert.Equal(t, first, router.Decide(context.Background(), RouterInput{Prompt: "where is my invoice"}))
	}
	assert.Equal(t, "billing", first.Route)
	assert.True(t, first.BranchSelected)
}
