// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

func TestBuildEntrypoint_NilTemplate(t *testing.T) {
	payload := map[string]interface{}{
		"foo": "bar",
	}

	result, err := BuildEntrypoint(nil, payload)
	require.NoError(t, err)

	// Should use payload directly
	resultMap := result.AsMap()
	assert.Equal(t, "bar", resultMap["foo"])
}

func TestBuildEntrypoint_EmptyPayloadAndTemplate(t *testing.T) {
	result, err := BuildEntrypoint(nil, nil)
	require.NoError(t, err)

	resultMap := result.AsMap()
	assert.Empty(t, resultMap)
}

func TestBuildEntrypoint_StaticDataOnly(t *testing.T) {
	staticData, _ := structpb.NewStruct(map[string]interface{}{
		"key1": "value1",
		"key2": float64(42),
	})

	template := &triggers_pb.EntrypointTemplate{
		StaticData: staticData,
	}

	result, err := BuildEntrypoint(template, nil)
	require.NoError(t, err)

	resultMap := result.AsMap()
	assert.Equal(t, "value1", resultMap["key1"])
	assert.Equal(t, float64(42), resultMap["key2"])
}

func TestBuildEntrypoint_CombinedTemplate(t *testing.T) {
	staticData, _ := structpb.NewStruct(map[string]interface{}{
		"source":  "slack",
		"version": "1.0",
	})

	template := &triggers_pb.EntrypointTemplate{
		StaticData: staticData,
	}

	payload := map[string]interface{}{
		"event": map[string]interface{}{
			"user": "U789",
		},
	}

	result, err := BuildEntrypoint(template, payload)
	require.NoError(t, err)

	resultMap := result.AsMap()
	// Static data should be present
	assert.Equal(t, "slack", resultMap["source"])
	assert.Equal(t, "1.0", resultMap["version"])
	// Full payload merged directly - "event" key from payload should be present
	assert.NotNil(t, resultMap["event"])
	event := resultMap["event"].(map[string]interface{})
	assert.Equal(t, "U789", event["user"])
}
