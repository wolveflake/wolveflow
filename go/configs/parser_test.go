// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"github.com/stretchr/testify/assert"
	"testing"
)

func TestParserSimpleConfig(t *testing.T) {
	jsonCfg := `{
		"workflows": [
			{
			}
		]
	}`

	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)
	assert.Equal(t, 1, len(cfg.GetWorkflows()))
}

func TestParserValidConfig(t *testing.T) {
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
          "processor": {}
        },
        {
          "id": 2,
          "name": "charge_bill",
          "inputs": [0, 1],
          "processor": {}
        },
        {
          "id": 3,
          "name": "upgrade_sku",
          "inputs": [0, 2],
          "processor": {}
        },
        {
          "id": 4,
          "name": "send_confirmation_email",
          "inputs": [3],
          "processor": {}
        },
        {
          "id": 5,
          "name": "send_confirmation_notification",
          "inputs": [3],
          "processor": {}
        }
      ]
    }
  ]
}`
	cfg, err := ParseConfigsJson([]byte(jsonCfg))
	assert.NoError(t, err)
	assert.Equal(t, 1, len(cfg.GetWorkflows()))
	wf := cfg.GetWorkflows()[0]
	assert.Equal(t, "1000", wf.GetId())
	assert.Equal(t, "sku_upgrade", wf.GetName())
	assert.Equal(t, "An example workflow to upgrade SKU.", wf.GetDescription())
	assert.Equal(t, 5, len(wf.GetSteps()))

	step1 := wf.GetSteps()[0]
	assert.Equal(t, uint32(1), step1.GetId())
	assert.Equal(t, "validate_input", step1.GetName())
	assert.Equal(t, []uint32{0}, step1.GetInputs())

	step2 := wf.GetSteps()[1]
	assert.Equal(t, uint32(2), step2.GetId())
	assert.Equal(t, "charge_bill", step2.GetName())
	assert.Equal(t, []uint32{0, 1}, step2.GetInputs())

	step3 := wf.GetSteps()[2]
	assert.Equal(t, uint32(3), step3.GetId())
	assert.Equal(t, "upgrade_sku", step3.GetName())
	assert.Equal(t, []uint32{0, 2}, step3.GetInputs())

	step4 := wf.GetSteps()[3]
	assert.Equal(t, uint32(4), step4.GetId())
	assert.Equal(t, "send_confirmation_email", step4.GetName())
	assert.Equal(t, []uint32{3}, step4.GetInputs())

	step5 := wf.GetSteps()[4]
	assert.Equal(t, uint32(5), step5.GetId())
	assert.Equal(t, "send_confirmation_notification", step5.GetName())
	assert.Equal(t, []uint32{3}, step5.GetInputs())
}
