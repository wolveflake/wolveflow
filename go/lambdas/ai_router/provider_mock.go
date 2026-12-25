// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package ai_router

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// MockModel is the model name reported for mock decisions.
const MockModel = "keyword-match"

// mockStemLength is how many leading characters two words must share to
// match, so "refund", "refunds" and "refunded" all match each other.
const mockStemLength = 5

var mockWordPattern = regexp.MustCompile(`[a-z0-9]+`)

// mockStopWords are frequent words in route descriptions that say nothing
// about which route a request belongs to.
var mockStopWords = map[string]bool{
	"about": true, "anything": true, "customer": true, "customers": true,
	"from": true, "have": true, "into": true, "issue": true, "issues": true,
	"other": true, "pick": true, "question": true, "questions": true,
	"request": true, "requests": true, "route": true, "something": true,
	"that": true, "their": true, "them": true, "they": true, "this": true,
	"when": true, "what": true, "which": true, "with": true, "your": true,
}

// mockSelector picks a route without calling a model: the route whose name
// and description share the most words with the request wins, ties go to the
// route listed first, and no shared word selects "continue". The same input
// always gives the same decision, so workflows can be run and tested without
// an API key. Every reason starts with "[mock]" so a mock decision is never
// mistaken for a model's.
type mockSelector struct{ routes []Route }

func (s mockSelector) Select(_ context.Context, request selectionRequest) (string, string, error) {
	requestStems := map[string]bool{}
	for _, word := range mockWords(request.UserContent) {
		requestStems[mockStem(word)] = true
	}

	best, bestMatches := "", []string(nil)
	for _, route := range s.routes {
		if strings.EqualFold(route.Name, ContinueRoute) {
			continue
		}
		var matches []string
		seen := map[string]bool{}
		for _, word := range mockWords(route.Name + " " + route.Description) {
			stem := mockStem(word)
			if requestStems[stem] && !seen[stem] {
				seen[stem] = true
				matches = append(matches, word)
			}
		}
		if len(matches) > len(bestMatches) {
			best, bestMatches = route.Name, matches
		}
	}

	if best == "" {
		return ContinueRoute, "[mock] no word from any route's name or description appears in the request", nil
	}
	return best, fmt.Sprintf("[mock] the request mentions %s, from the %q route", quoteWords(bestMatches), best), nil
}

// mockWords returns the lower-case words of text that are long enough to
// carry meaning and are not stop words.
func mockWords(text string) []string {
	var words []string
	for _, word := range mockWordPattern.FindAllString(strings.ToLower(text), -1) {
		if len(word) >= 4 && !mockStopWords[word] {
			words = append(words, word)
		}
	}
	return words
}

func mockStem(word string) string {
	if len(word) > mockStemLength {
		return word[:mockStemLength]
	}
	return word
}

func quoteWords(words []string) string {
	quoted := make([]string, len(words))
	for i, word := range words {
		quoted[i] = fmt.Sprintf("%q", word)
	}
	return strings.Join(quoted, ", ")
}
