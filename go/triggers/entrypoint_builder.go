// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"google.golang.org/protobuf/types/known/structpb"

	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// BuildEntrypoint constructs a workflow entrypoint from the template and trigger payload.
// The full trigger payload is always merged into the entrypoint.
func BuildEntrypoint(template *triggers_pb.EntrypointTemplate, payload map[string]interface{}) (*structpb.Struct, error) {
	if template == nil {
		// No template - use payload directly or empty struct
		if payload != nil {
			return structpb.NewStruct(payload)
		}
		return structpb.NewStruct(map[string]interface{}{})
	}

	result := make(map[string]interface{})

	// Start with static data if provided
	if template.GetStaticData() != nil {
		for k, v := range template.GetStaticData().AsMap() {
			result[k] = v
		}
	}

	// Always merge full payload
	if payload != nil {
		for k, v := range payload {
			result[k] = v
		}
	}

	return structpb.NewStruct(result)
}
