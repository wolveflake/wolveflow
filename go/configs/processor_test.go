// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"testing"

	"github.com/stretchr/testify/assert"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// Tests for HTTP Processor

func TestNewProcessor_HTTP(t *testing.T) {
	proc, err := newProcessor(&model_pb.Processor{
		Type: &model_pb.Processor_Http{
			Http: &model_pb.HttpProcessor{
				Lambdas: []*model_pb.Lambda{
					{Url: "http://example.com/one", Weight: 10},
					{Url: "http://example.com/two"},
				},
				MaxRetries:         3,
				MaxExecutionTimeMs: 500,
			},
		},
	})
	assert.NoError(t, err)
	assert.True(t, proc.IsHTTP())
	assert.False(t, proc.IsDelayed())
	assert.False(t, proc.IsApproval())
	assert.Equal(t, ProcessorTypeHTTP, proc.Type())
	assert.Len(t, proc.Lambdas, 2)
	assert.Equal(t, uint32(3), proc.MaxRetries())
	assert.Equal(t, uint64(500), proc.MaxExecutionTimeMs())
	assert.Equal(t, "http://example.com/one", proc.Lambdas[0].URLString())
}

func TestNewProcessor_HTTP_NoLambdas(t *testing.T) {
	_, err := newProcessor(&model_pb.Processor{
		Type: &model_pb.Processor_Http{
			Http: &model_pb.HttpProcessor{
				Lambdas: []*model_pb.Lambda{},
			},
		},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "at least one lambda is required")
}

func TestNewProcessor_HTTP_DuplicateURL(t *testing.T) {
	_, err := newProcessor(&model_pb.Processor{
		Type: &model_pb.Processor_Http{
			Http: &model_pb.HttpProcessor{
				Lambdas: []*model_pb.Lambda{
					{Url: "http://example.com/one"},
					{Url: "http://example.com/one"},
				},
			},
		},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate url")
}

func TestNewProcessor_HTTP_MissingURL(t *testing.T) {
	_, err := newProcessor(&model_pb.Processor{
		Type: &model_pb.Processor_Http{
			Http: &model_pb.HttpProcessor{
				Lambdas: []*model_pb.Lambda{
					{Url: ""},
				},
			},
		},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "url is required")
}

// Tests for Delayed Processor

func TestNewProcessor_Delayed(t *testing.T) {
	proc, err := newProcessor(&model_pb.Processor{
		Type: &model_pb.Processor_Delayed{
			Delayed: &model_pb.DelayedProcessor{
				DurationMs: 5000,
			},
		},
	})
	assert.NoError(t, err)
	assert.True(t, proc.IsDelayed())
	assert.False(t, proc.IsHTTP())
	assert.False(t, proc.IsApproval())
	assert.Equal(t, ProcessorTypeDelayed, proc.Type())
	assert.Nil(t, proc.Lambdas)
	assert.Equal(t, uint64(5000), proc.DelayDurationMs())
	// MaxRetries and MaxExecutionTimeMs are 0 for non-HTTP processors
	assert.Equal(t, uint32(0), proc.MaxRetries())
	assert.Equal(t, uint64(0), proc.MaxExecutionTimeMs())
}

func TestNewProcessor_Delayed_ZeroDuration(t *testing.T) {
	_, err := newProcessor(&model_pb.Processor{
		Type: &model_pb.Processor_Delayed{
			Delayed: &model_pb.DelayedProcessor{
				DurationMs: 0,
			},
		},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "duration_ms is required")
}

// Tests for Approval Processor

func TestNewProcessor_Approval(t *testing.T) {
	proc, err := newProcessor(&model_pb.Processor{
		Type: &model_pb.Processor_Approval{
			Approval: &model_pb.ApprovalProcessor{},
		},
	})
	assert.NoError(t, err)
	assert.True(t, proc.IsApproval())
	assert.False(t, proc.IsHTTP())
	assert.False(t, proc.IsDelayed())
	assert.Equal(t, ProcessorTypeApproval, proc.Type())
	assert.Nil(t, proc.Lambdas)
	assert.Equal(t, uint64(0), proc.DelayDurationMs())
	// MaxRetries and MaxExecutionTimeMs are 0 for non-HTTP processors
	assert.Equal(t, uint32(0), proc.MaxRetries())
	assert.Equal(t, uint64(0), proc.MaxExecutionTimeMs())
}

// Test that no type fails

func TestNewProcessor_NoType(t *testing.T) {
	_, err := newProcessor(&model_pb.Processor{})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "processor type must be specified")
}
