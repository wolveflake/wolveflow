// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"encoding/json"
	"fmt"
	"os"

	"google.golang.org/protobuf/encoding/protojson"

	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// TriggerConfigList represents a list of triggers in JSON config format.
type TriggerConfigList struct {
	Triggers []*triggers_pb.Trigger `json:"triggers"`
}

// LoadTriggersFromFile loads trigger configurations from a JSON file.
// The file should contain a JSON object with a "triggers" array.
//
// Example file format:
//
//	{
//	  "triggers": [
//	    {
//	      "trigger_id": "my-webhook",
//	      "name": "My Webhook Trigger",
//	      "type": "TRIGGER_TYPE_WEBHOOK",
//	      "status": "TRIGGER_STATUS_ENABLED",
//	      "webhook_config": {
//	        "url_path": "/webhooks/my-webhook"
//	      },
//	      "workflow_cfg_id": "my-workflow"
//	    }
//	  ]
//	}
func LoadTriggersFromFile(filePath string) ([]*triggers_pb.Trigger, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read triggers config file: %w", err)
	}

	return ParseTriggersFromJSON(string(data))
}

// ParseTriggersFromJSON parses trigger configurations from a JSON string.
// The JSON should contain a "triggers" array with trigger definitions.
//
// Supports both standard JSON and protobuf JSON format (with enum names).
func ParseTriggersFromJSON(jsonStr string) ([]*triggers_pb.Trigger, error) {
	if jsonStr == "" {
		return nil, nil
	}

	// First try to parse as a wrapper object with "triggers" array
	var configList TriggerConfigList
	if err := parseJSONWithProto([]byte(jsonStr), &configList); err == nil && len(configList.Triggers) > 0 {
		return configList.Triggers, nil
	}

	// Try parsing as a direct array of triggers
	var triggers []*triggers_pb.Trigger
	if err := parseJSONArrayWithProto([]byte(jsonStr), &triggers); err == nil {
		return triggers, nil
	}

	// Try parsing as a single trigger
	var singleTrigger triggers_pb.Trigger
	if err := protojson.Unmarshal([]byte(jsonStr), &singleTrigger); err == nil {
		return []*triggers_pb.Trigger{&singleTrigger}, nil
	}

	return nil, fmt.Errorf("failed to parse triggers JSON: invalid format")
}

// parseJSONWithProto attempts to parse JSON into TriggerConfigList using protojson.
func parseJSONWithProto(data []byte, configList *TriggerConfigList) error {
	// Parse the wrapper object to extract the triggers array
	var wrapper struct {
		Triggers []json.RawMessage `json:"triggers"`
	}
	if err := json.Unmarshal(data, &wrapper); err != nil {
		return err
	}

	configList.Triggers = make([]*triggers_pb.Trigger, 0, len(wrapper.Triggers))
	for _, raw := range wrapper.Triggers {
		var trigger triggers_pb.Trigger
		if err := protojson.Unmarshal(raw, &trigger); err != nil {
			return fmt.Errorf("failed to parse trigger: %w", err)
		}
		configList.Triggers = append(configList.Triggers, &trigger)
	}

	return nil
}

// parseJSONArrayWithProto attempts to parse a JSON array of triggers.
func parseJSONArrayWithProto(data []byte, triggers *[]*triggers_pb.Trigger) error {
	var rawTriggers []json.RawMessage
	if err := json.Unmarshal(data, &rawTriggers); err != nil {
		return err
	}

	*triggers = make([]*triggers_pb.Trigger, 0, len(rawTriggers))
	for _, raw := range rawTriggers {
		var trigger triggers_pb.Trigger
		if err := protojson.Unmarshal(raw, &trigger); err != nil {
			return fmt.Errorf("failed to parse trigger: %w", err)
		}
		*triggers = append(*triggers, &trigger)
	}

	return nil
}

// LoadTriggersConfig loads triggers from either a file path or inline JSON string.
// If configFile is non-empty, it loads from the file.
// If configJSON is non-empty, it parses the JSON string.
// If both are provided, file takes precedence.
// Returns nil if both are empty.
func LoadTriggersConfig(configFile, configJSON string) ([]*triggers_pb.Trigger, error) {
	if configFile != "" {
		return LoadTriggersFromFile(configFile)
	}
	if configJSON != "" {
		return ParseTriggersFromJSON(configJSON)
	}
	return nil, nil
}
