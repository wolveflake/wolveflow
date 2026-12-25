package defines data model to define workflow.

Example workflow to upgrade SKU:
sku_upgrade event -> validate event -> charge CC-> upgrade -> [send both confirmation email AND notification] -> end

```json
{
  "workflows": [
    {
      "id": 1000,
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
}
```

Conditional routing defines the reusable decision catalog on the processor and
binds each name to a target through that target's inbound dependency:

```json
{
  "steps": [
    {
      "id": 1,
      "name": "router",
      "processor": {
        "configuration_values": {
          "routes": [
            {"name": "faq", "description": "A general support question"},
            {"name": "billing", "description": "A billing question"},
            {"name": "continue", "description": "Everything else"}
          ]
        }
      }
    },
    {
      "id": 2,
      "name": "answer_faq",
      "dependencies": [{"step_id": 1, "branches": ["faq", "billing"]}]
    },
    {
      "id": 3,
      "name": "continue_processing",
      "dependencies": [{"step_id": 1, "branches": ["continue"]}]
    }
  ]
}
```

Each branch is connected exactly once, though multiple branches may share one
target. Existing workflows may keep using numeric `inputs`; a step must not mix
`inputs` and `dependencies`.
