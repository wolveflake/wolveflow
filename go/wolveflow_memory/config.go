// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package wolveflow_memory

import (
	"encoding/json"
	"fmt"
	"os"

	"google.golang.org/protobuf/encoding/protojson"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// LoadWorkflowsFromFile loads workflow configurations from a JSON file.
// The file should contain a JSON object with a "workflows" array.
//
// Example file format:
//
//	{
//	  "workflows": [
//	    {
//	      "id": "my-workflow",
//	      "name": "My Workflow",
//	      "steps": [...]
//	    }
//	  ]
//	}
func LoadWorkflowsFromFile(filePath string) ([]*model_pb.Workflow, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read workflows config file: %w", err)
	}

	return ParseWorkflowsFromJSON(string(data))
}

// ParseWorkflowsFromJSON parses workflow configurations from a JSON string.
func ParseWorkflowsFromJSON(jsonStr string) ([]*model_pb.Workflow, error) {
	if jsonStr == "" {
		return nil, nil
	}

	// Try parsing as a wrapper object with "workflows" array
	var wrapper struct {
		Workflows []json.RawMessage `json:"workflows"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &wrapper); err == nil && len(wrapper.Workflows) > 0 {
		workflows := make([]*model_pb.Workflow, 0, len(wrapper.Workflows))
		for _, raw := range wrapper.Workflows {
			var wf model_pb.Workflow
			if err := protojson.Unmarshal(raw, &wf); err != nil {
				return nil, fmt.Errorf("failed to parse workflow: %w", err)
			}
			workflows = append(workflows, &wf)
		}
		return workflows, nil
	}

	// Try parsing as a single workflow
	var singleWf model_pb.Workflow
	if err := protojson.Unmarshal([]byte(jsonStr), &singleWf); err == nil && singleWf.GetName() != "" {
		return []*model_pb.Workflow{&singleWf}, nil
	}

	return nil, fmt.Errorf("failed to parse workflows JSON: invalid format")
}

// LoadWorkflowsConfig loads workflows from either a file path or inline JSON string.
// If configFile is non-empty, it loads from the file.
// If configJSON is non-empty, it parses the JSON string.
// Returns nil if both are empty.
func LoadWorkflowsConfig(configFile, configJSON string) ([]*model_pb.Workflow, error) {
	if configFile != "" {
		return LoadWorkflowsFromFile(configFile)
	}
	if configJSON != "" {
		return ParseWorkflowsFromJSON(configJSON)
	}
	return nil, nil
}
