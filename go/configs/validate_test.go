// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateNoFutureUsedSteps(t *testing.T) {
	jsonCfg := `{
  "workflows": [
    {
      "id": "1000",
      "name": "test1",
      "description": "invalid - future usage",
      "steps": [
        {
          "id": 1,
          "name": "first_step",
          "inputs": [0],
          "processor": {
            "http": {
              "lambdas": [
                {
                  "url": "http://localhost:8080/lambda1"
                }
              ]
            }
          }
        },
        {
          "id": 2,
          "name": "second_step",
          "inputs": [0, 3],
          "processor": {
            "http": {
              "lambdas": [
                {
                  "url": "http://localhost:8080/lambda2"
                }
              ]
            }
          }
        },
        {
          "id": 3,
          "name": "third_step",
          "inputs": [0, 2],
          "processor": {
            "http": {
              "lambdas": [
                {
                  "url": "http://localhost:8080/lambda3"
                }
              ]
            }
          }
        }
      ]
    }
  ]
}`

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)
	assert.Equal(t, 1, len(cfg.GetWorkflows()))

	wf, err := NewWorkflow(cfg.Workflows[0])
	assert.NoError(t, err)

	err = Validate(wf)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "workflow refers to future step")
}

func TestValidateDuplicateStepNames(t *testing.T) {
	jsonCfg := `{
  "workflows": [
    {
      "id": "1000",
      "name": "test1",
      "description": "invalid - duplicate step names",
      "steps": [
        {
          "id": 1,
          "name": "duplicate_name",
          "inputs": [0],
          "processor": {
            "http": {
              "lambdas": [
                {
                  "url": "http://localhost:8080/lambda1"
                }
              ]
            }
          }
        },
        {
          "id": 2,
          "name": "duplicate_name",
          "inputs": [1],
          "processor": {
            "http": {
              "lambdas": [
                {
                  "url": "http://localhost:8080/lambda2"
                }
              ]
            }
          }
        }
      ]
    }
  ]
}`

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)
	assert.Equal(t, 1, len(cfg.GetWorkflows()))

	// NewWorkflow catches duplicate step names at construction time
	_, err = NewWorkflow(cfg.Workflows[0])
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate step name duplicate_name in workflow test1")
}

func TestValidateInputMappings_Valid(t *testing.T) {
	jsonCfg := `{
  "workflows": [
    {
      "id": "1000",
      "name": "test1",
      "steps": [
        {
          "id": 1,
          "name": "first_step",
          "inputs": [0],
          "inputMappings": {
            "channel": "entry.channel",
            "text": "entry.text"
          },
          "processor": {
            "http": {
              "lambdas": [{"url": "http://localhost:8080/lambda1"}]
            }
          }
        }
      ]
    }
  ]
}`

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)

	wf, err := NewWorkflow(cfg.Workflows[0])
	assert.NoError(t, err)

	err = Validate(wf)
	assert.NoError(t, err)
}

func TestValidateInputMappings_EmptySrc(t *testing.T) {
	jsonCfg := `{
  "workflows": [
    {
      "id": "1000",
      "name": "test1",
      "steps": [
        {
          "id": 1,
          "name": "first_step",
          "inputs": [0],
          "inputMappings": {
            "channel": ""
          },
          "processor": {
            "http": {
              "lambdas": [{"url": "http://localhost:8080/lambda1"}]
            }
          }
        }
      ]
    }
  ]
}`

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)

	wf, err := NewWorkflow(cfg.Workflows[0])
	assert.NoError(t, err)

	err = Validate(wf)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "empty src")
}

func TestValidateInputMappings_SrcStepNotInInputs(t *testing.T) {
	jsonCfg := `{
  "workflows": [
    {
      "id": "1000",
      "name": "test1",
      "steps": [
        {
          "id": 1,
          "name": "first_step",
          "inputs": [0],
          "inputMappings": {
            "channel": "nonexistent_step.field"
          },
          "processor": {
            "http": {
              "lambdas": [{"url": "http://localhost:8080/lambda1"}]
            }
          }
        }
      ]
    }
  ]
}`

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)

	wf, err := NewWorkflow(cfg.Workflows[0])
	assert.NoError(t, err)

	err = Validate(wf)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not in its inputs")
}

func TestValidateInputMappings_SrcTooFewSegments(t *testing.T) {
	jsonCfg := `{
  "workflows": [
    {
      "id": "1000",
      "name": "test1",
      "steps": [
        {
          "id": 1,
          "name": "first_step",
          "inputs": [0],
          "inputMappings": {
            "channel": "entry"
          },
          "processor": {
            "http": {
              "lambdas": [{"url": "http://localhost:8080/lambda1"}]
            }
          }
        }
      ]
    }
  ]
}`

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)

	wf, err := NewWorkflow(cfg.Workflows[0])
	assert.NoError(t, err)

	err = Validate(wf)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "fewer than 2 segments")
}

func TestValidateInputMappings_ReservedDst(t *testing.T) {
	reserved := []string{"workflowId", "stepId", "inputs"}
	for _, dst := range reserved {
		t.Run(dst, func(t *testing.T) {
			jsonCfg := `{
  "workflows": [
    {
      "id": "1000",
      "name": "test1",
      "steps": [
        {
          "id": 1,
          "name": "first_step",
          "inputs": [0],
          "inputMappings": {
            "` + dst + `": "entry.channel"
          },
          "processor": {
            "http": {
              "lambdas": [{"url": "http://localhost:8080/lambda1"}]
            }
          }
        }
      ]
    }
  ]
}`

			cfg, err := ParseConfigsJson([]byte(jsonCfg))
			assert.NoError(t, err)

			wf, err := NewWorkflow(cfg.Workflows[0])
			assert.NoError(t, err)

			err = Validate(wf)
			assert.Error(t, err)
			assert.Contains(t, err.Error(), "reserved field name")
		})
	}
}

// --- Schema validation tests ---

// helper to build a two-step workflow JSON with schemas on processors.
// step 1 ("first_step") has output_schema, step 2 ("second_step") has input_schema and maps from first_step.
func schemaWorkflowJSON(step1OutputSchema, step2InputSchema, inputMappings string) string {
	return `{
  "workflows": [
    {
      "id": "1000",
      "name": "test1",
      "steps": [
        {
          "id": 1,
          "name": "first_step",
          "inputs": [0],
          "processor": {
            "http": {
              "lambdas": [{"url": "http://localhost:8080/lambda1"}]
            }` + step1OutputSchema + `
          }
        },
        {
          "id": 2,
          "name": "second_step",
          "inputs": [1],
          "inputMappings": {` + inputMappings + `},
          "processor": {
            "http": {
              "lambdas": [{"url": "http://localhost:8080/lambda2"}]
            }` + step2InputSchema + `
          }
        }
      ]
    }
  ]
}`
}

func TestValidateSchema_ValidMappingMatchingSchemas(t *testing.T) {
	jsonCfg := schemaWorkflowJSON(
		`,
            "outputSchema": {
              "result": {"type": "string"},
              "count": {"type": "number"}
            }`,
		`,
            "inputSchema": {
              "text": {"type": "string"},
              "num": {"type": "number"}
            }`,
		`
              "text": "first_step.result",
              "num": "first_step.count"
            `,
	)

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)
	wf, err := NewWorkflow(cfg.Workflows[0])
	assert.NoError(t, err)
	err = Validate(wf)
	assert.NoError(t, err)
}

func TestValidateSchema_NonexistentOutputField(t *testing.T) {
	jsonCfg := schemaWorkflowJSON(
		`,
            "outputSchema": {
              "result": {"type": "string"}
            }`,
		`,
            "inputSchema": {
              "text": {"type": "string"}
            }`,
		`
              "text": "first_step.nonexistent"
            `,
	)

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)
	wf, err := NewWorkflow(cfg.Workflows[0])
	assert.NoError(t, err)
	err = Validate(wf)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "does not exist in step \"first_step\" output schema")
}

func TestValidateSchema_NonexistentInputField(t *testing.T) {
	jsonCfg := schemaWorkflowJSON(
		`,
            "outputSchema": {
              "result": {"type": "string"}
            }`,
		`,
            "inputSchema": {
              "text": {"type": "string"}
            }`,
		`
              "nonexistent": "first_step.result"
            `,
	)

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)
	wf, err := NewWorkflow(cfg.Workflows[0])
	assert.NoError(t, err)
	err = Validate(wf)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "does not exist in its input schema")
}

func TestValidateSchema_TypeMismatch(t *testing.T) {
	jsonCfg := schemaWorkflowJSON(
		`,
            "outputSchema": {
              "count": {"type": "number"}
            }`,
		`,
            "inputSchema": {
              "text": {"type": "string"}
            }`,
		`
              "text": "first_step.count"
            `,
	)

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)
	wf, err := NewWorkflow(cfg.Workflows[0])
	assert.NoError(t, err)
	err = Validate(wf)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "type mismatch")
}

func TestValidateSchema_RequiredFieldMissing(t *testing.T) {
	jsonCfg := schemaWorkflowJSON(
		`,
            "outputSchema": {
              "result": {"type": "string"}
            }`,
		`,
            "inputSchema": {
              "text": {"type": "string", "required": true},
              "optional_field": {"type": "string"}
            }`,
		`
              "optional_field": "first_step.result"
            `,
	)

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)
	wf, err := NewWorkflow(cfg.Workflows[0])
	assert.NoError(t, err)
	err = Validate(wf)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "missing required input mapping for field \"text\"")
}

func TestValidateSchema_NoSchemasBackwardCompatible(t *testing.T) {
	jsonCfg := schemaWorkflowJSON(
		``,
		``,
		`
              "anything": "first_step.whatever"
            `,
	)

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)
	wf, err := NewWorkflow(cfg.Workflows[0])
	assert.NoError(t, err)
	err = Validate(wf)
	assert.NoError(t, err)
}

func TestValidateSchema_PartialSchemaSkipsValidation(t *testing.T) {
	// Source has output schema, but destination has no input schema → skip validation
	jsonCfg := schemaWorkflowJSON(
		`,
            "outputSchema": {
              "result": {"type": "string"}
            }`,
		``,
		`
              "text": "first_step.result"
            `,
	)

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)
	wf, err := NewWorkflow(cfg.Workflows[0])
	assert.NoError(t, err)
	err = Validate(wf)
	assert.NoError(t, err)

	// Destination has input schema, but source has no output schema → skip validation
	jsonCfg2 := schemaWorkflowJSON(
		``,
		`,
            "inputSchema": {
              "text": {"type": "string", "required": true}
            }`,
		`
              "text": "first_step.result"
            `,
	)

	cfg2, err := ParseConfigsJson([]byte(jsonCfg2))
	assert.NoError(t, err)
	wf2, err := NewWorkflow(cfg2.Workflows[0])
	assert.NoError(t, err)
	err = Validate(wf2)
	assert.NoError(t, err)
}
