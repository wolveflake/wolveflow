// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"context"
	"time"

	"testing"

	//"encoding/json"
	//"github.com/bazelbuild/rules_go/go/runfiles"
	//"github.com/stretchr/testify/assert"
	//"os"
	//"path/filepath"
	"github.com/stretchr/testify/assert"
)

func TestSimple(t *testing.T) {
	jsonCfg := `{
  "workflows": [
    {
      "id": "1000",
      "name": "sku_upgrade",
      "description": "An example workflow to upgrade SKU.",
      "steps": [
        {
          "id": 1,
          "name": "validate_input",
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
          "name": "charge_bill",
          "inputs": [0, 1],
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
          "name": "upgrade_sku",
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
        },
        {
          "id": 4,
          "name": "send_confirmation_email",
          "inputs": [3],
          "processor": {
            "http": {
              "lambdas": [
                {
                  "url": "http://localhost:8080/lambda4"
                }
              ]
            }
          }
        },
        {
          "id": 5,
          "name": "send_confirmation_notification",
          "inputs": [3],
          "processor": {
            "http": {
              "lambdas": [
                {
                  "url": "http://localhost:8080/lambda5",
                  "weight": 100
                },
                {
                  "url": "http://localhost:8080/lambda6",
                  "weight": 100
                }
              ]
            }
          }
        }
      ]
    }
  ]
}`
	cfgProto, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)
	assert.NotNil(t, cfgProto)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cfg, err := NewConfigs(ctx, cfgProto)
	assert.NoError(t, err)
	assert.NotNil(t, cfg)

	wf, ok := cfg.workflowByName["sku_upgrade"]
	assert.True(t, ok)
	assert.NotNil(t, wf)

	input0Deps, err := wf.StepsByInput(0)
	assert.NoError(t, err)
	assert.Equal(t, 3, len(input0Deps))

	input1Deps, err := wf.StepsByInput(1)
	assert.NoError(t, err)
	assert.Equal(t, []uint32{2}, input1Deps)

	input2Deps, err := wf.StepsByInput(2)
	assert.NoError(t, err)
	assert.Equal(t, []uint32{3}, input2Deps)

	input3Deps, err := wf.StepsByInput(3)
	assert.NoError(t, err)
	assert.Equal(t, []uint32{4, 5}, input3Deps)
}
