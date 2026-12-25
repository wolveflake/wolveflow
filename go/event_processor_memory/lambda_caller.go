// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package event_processor_memory

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"time"

	"google.golang.org/grpc/metadata"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/configs"
)

// LambdaCaller handles calling lambda endpoints with retry logic.
type LambdaCaller struct {
	httpClient *http.Client
}

// NewLambdaCaller creates a new LambdaCaller with the given HTTP client.
func NewLambdaCaller(httpClient *http.Client) *LambdaCaller {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &LambdaCaller{
		httpClient: httpClient,
	}
}

// CallLambdaWithRetry calls the selected lambda with retry logic based on processor configuration.
func (c *LambdaCaller) CallLambdaWithRetry(ctx context.Context, processor *configs.Processor, payload []byte) ([]byte, error) {
	if len(processor.Lambdas) == 0 {
		return nil, fmt.Errorf("no lambdas configured for processor")
	}

	maxRetries := processor.MaxRetries()
	maxExecutionTimeMs := processor.MaxExecutionTimeMs()

	// Create a timeout context if max execution time is set
	if maxExecutionTimeMs > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(maxExecutionTimeMs)*time.Millisecond)
		defer cancel()
	}

	var lastErr error
	for attempt := uint32(0); attempt <= maxRetries; attempt++ {
		// Select a lambda using weighted random selection
		lambda := selectLambda(processor.Lambdas)
		if lambda == nil {
			return nil, fmt.Errorf("failed to select lambda")
		}

		response, err := c.callLambda(ctx, lambda, payload)
		if err == nil {
			return response, nil
		}

		lastErr = err

		// Check if context is done before retrying
		if ctx.Err() != nil {
			return nil, fmt.Errorf("context cancelled: %w", ctx.Err())
		}

		// Exponential backoff before retry
		if attempt < maxRetries {
			backoffMs := 100 * (1 << attempt) // 100ms, 200ms, 400ms, ...
			select {
			case <-time.After(time.Duration(backoffMs) * time.Millisecond):
			case <-ctx.Done():
				return nil, fmt.Errorf("context cancelled during backoff: %w", ctx.Err())
			}
		}
	}

	return nil, fmt.Errorf("lambda call failed after %d retries: %w", maxRetries, lastErr)
}

// callLambda makes a single HTTP call to the lambda endpoint.
func (c *LambdaCaller) callLambda(ctx context.Context, lambda *configs.Lambda, payload []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, lambda.URLString(), bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	// Forward tenant info from the gRPC incoming context onto the HTTP call so
	// downstream lambdas have the caller's org/user identity (e.g. for audit
	// logs or per-tenant rate limits).
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		for _, key := range []string{auth.HeaderOrgID, auth.HeaderUserID, auth.HeaderOrgRole} {
			if vals := md.Get(key); len(vals) > 0 && vals[0] != "" {
				req.Header.Set(key, vals[0])
			}
		}
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	// Success on 2xx status codes
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return body, nil
	}

	// Return error for non-2xx status codes
	return nil, fmt.Errorf("lambda returned status %d: %s", resp.StatusCode, string(body))
}

// selectLambda selects a lambda using weighted random selection.
func selectLambda(lambdas []*configs.Lambda) *configs.Lambda {
	if len(lambdas) == 0 {
		return nil
	}
	if len(lambdas) == 1 {
		return lambdas[0]
	}

	// Calculate total weight
	totalWeight := uint32(0)
	for _, lambda := range lambdas {
		totalWeight += lambda.Weight
	}

	if totalWeight == 0 {
		// If all weights are 0, select randomly
		return lambdas[rand.Intn(len(lambdas))]
	}

	// Select by weight
	target := rand.Uint32() % totalWeight
	current := uint32(0)

	for _, lambda := range lambdas {
		current += lambda.Weight
		if target < current {
			return lambda
		}
	}

	// Fallback (shouldn't happen)
	return lambdas[len(lambdas)-1]
}
