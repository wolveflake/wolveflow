# Workflow State Engine

The Workflow State Engine is a robust, event-driven execution framework for managing complex, multi-step workflows with support for sub-workflow composition. It provides durable state management, automatic step progression, and parent-child workflow relationships.

## Table of Contents

- [Overview](#overview)
- [Core Concepts](#core-concepts)
- [State Management Architecture](#state-management-architecture)
- [Workflow Lifecycle](#workflow-lifecycle)
- [Step State Transitions](#step-state-transitions)
- [Sub-Workflow Support](#sub-workflow-support)
- [API Reference](#api-reference)
- [Usage Examples](#usage-examples)
- [Thread Safety](#thread-safety)

## Overview

The state engine manages workflow execution by:
- Tracking the state of each step in a workflow
- Processing events to advance workflow execution
- Creating and enqueueing events for dependent steps
- Supporting hierarchical workflows through sub-workflow composition
- Ensuring durable persistence of execution state

### Key Features

✅ **Event-Driven Execution**: Workflows progress through event-based state updates
✅ **Lazy Step Initialization**: Step states are created on-demand as they become active
✅ **Sub-Workflow Composition**: Steps can trigger child workflows for complex operations
✅ **Durable State**: All state changes are persisted for recovery and audit
✅ **Concurrent Execution**: Thread-safe operations with mutex-based locking
✅ **Result Step Configuration**: Define which steps produce final workflow outputs

## Core Concepts

### Workflow

A workflow is a directed acyclic graph (DAG) of steps that defines a computational process. Each workflow has:

- **ID**: Unique identifier for the workflow definition
- **Name**: Human-readable name
- **Steps**: Collection of computational units to execute
- **Result Step IDs**: Steps whose completion determines workflow completion

**Proto Definition**: `proto/model/workflow.proto#Workflow`

```protobuf
message Workflow {
  string id = 1;
  string name = 2;
  string description = 3;
  repeated Step steps = 4;
  repeated uint32 result_step_ids = 5;  // If empty, highest step ID is the result
}
```

### Step

A step is a unit of computation within a workflow. Each step has:

- **ID**: Unique identifier within the workflow
- **Name**: Human-readable name
- **Inputs**: List of step IDs that must complete before this step executes
- **Processor**: The computational logic to execute (lambda, service, etc.)

**Proto Definition**: `proto/model/steps.proto#Step`

```protobuf
message Step {
  uint32 id = 1;
  string name = 2;
  repeated uint32 inputs = 3;
  oneof processor_ref {
    string processor_id = 4;
    Processor processor = 5;
  }
}
```

### Event

An event represents a trigger for workflow progression. Events carry:

- **Event ID**: Unique identifier
- **Payload**: Business data for step processing
- **Creation Time**: When the event was created

**Proto Definition**: `proto/model/states.proto#Event`

### EventState

EventState tracks the execution context of an event:

- **Event ID**: Links to the Event
- **Workflow ID**: Which workflow this event belongs to
- **Step ID**: Which step this event triggers
- **Workflow Configuration**: Optional sub-workflow to trigger

**Proto Definition**: `proto/model/states.proto#EventState`

```protobuf
message EventState {
  string event_id = 1;
  string workflow_id = 2;
  uint32 step_id = 3;
  int64 mtime = 5;

  // Optional: trigger sub-workflow
  oneof workflow {
    string workflow_cfg_id = 10;
    Workflow workflow_cfg = 11;
  }
}
```

## State Management Architecture

### WorkflowState

The `WorkflowState` struct is the central component that manages workflow execution state. It encapsulates:

- **Execution State**: Current status of all steps
- **Configuration**: Workflow definition and dependencies
- **Models**: Interfaces for persistence and event management
- **Concurrency Control**: Mutex for thread-safe operations

**Go Definition**: `go/state_engine/workflow.go#WorkflowState`

```go
type WorkflowState struct {
    proto              *model_pb.WorkflowState
    mu                 sync.Mutex
    workflowCfg        *configs.Workflow
    log                *zap.SugaredLogger
    workflowModel      model.Workflow
    eventModel         model.Event
    idGenerator        model.IdGenerator
    configurationModel model.Configuration
}
```

### StepState

Each step in a workflow has an associated state tracking its progress:

**Proto Definition**: `proto/model/states.proto#StepState`

```protobuf
message StepState {
  uint32 step_id = 1;
  int64 mtime = 2;
  StepStatus status = 3;
  string event_id = 4;
  string workflow_id = 5;  // For sub-workflows

  enum StepStatus {
    PENDING_INPUTS = 0;        // Waiting for dependencies
    EVENT_IN_PROGRESS = 1;     // Event being processed
    WORKFLOW_IN_PROGRESS = 2;  // Sub-workflow executing
    COMPLETED = 3;             // Step finished
  }
}
```

### State Persistence

The `WorkflowState` proto message captures the complete execution state:

```protobuf
message WorkflowState {
  string workflow_id = 1;
  int64 ctime = 2;                          // Creation time
  int64 mtime = 3;                          // Last modification time
  map<uint32, StepState> steps = 4;        // Step ID -> Step State
  oneof configuration {                     // Workflow definition
    string workflow_cfg_id = 10;
    Workflow workflow_cfg = 11;
  }
  string parent_workflow_id = 6;           // For sub-workflows
}
```

## Workflow Lifecycle

### 1. Workflow Creation

```
┌─────────────────────────────────────────┐
│  NewWorkflowState(config, params)       │
│                                         │
│  • Generate unique workflow ID          │
│  • Initialize empty step state map      │
│  • Set creation/modification timestamps │
│  • NOT persisted until PersistState()   │
└─────────────────────────────────────────┘
```

**API**: `NewWorkflowState()` creates a new workflow instance
**Initial State**: No steps created yet (lazy initialization)

### 2. Workflow Execution

```
┌────────────────────────────────────────────────────┐
│  HandleEventStateUpdate(eventState)                │
│                                                    │
│  1. Validate event belongs to this workflow       │
│  2. Get or create step state                      │
│  3. Check if step already completed (idempotent)  │
│  4. Process based on step status:                 │
│     • EVENT_IN_PROGRESS → Complete & trigger next │
│     • WORKFLOW_IN_PROGRESS → Wait for sub-flow    │
│  5. If eventState has workflow → trigger sub-flow │
│  6. Mark step COMPLETED                           │
│  7. Identify & enqueue next steps                 │
│  8. Persist state                                 │
└────────────────────────────────────────────────────┘
```

**API**: `HandleEventStateUpdate()` is the main execution entry point
**Triggers**: Called when an event completes processing

### 3. Workflow Loading

```
┌──────────────────────────────────────────┐
│  LoadWorkflowState(workflowId, params)   │
│                                          │
│  1. Load workflow state from storage     │
│  2. Extract workflow config ID           │
│  3. Load workflow configuration          │
│  4. Construct WorkflowState instance     │
└──────────────────────────────────────────┘
```

**API**: `LoadWorkflowState()` resumes existing workflows
**Use Case**: Recovering from restarts, inspecting state

## Step State Transitions

### Normal Execution Flow

```
PENDING_INPUTS
      │
      │ Dependencies satisfied
      │ Event created & enqueued
      ▼
EVENT_IN_PROGRESS
      │
      │ Event processing completed
      │ HandleEventStateUpdate() called
      ▼
  COMPLETED
      │
      │ Trigger next steps
      ▼
Next steps → PENDING_INPUTS
```

### Sub-Workflow Execution Flow

```
EVENT_IN_PROGRESS
      │
      │ EventState contains workflow config
      │ Sub-workflow created
      ▼
WORKFLOW_IN_PROGRESS
      │
      │ Sub-workflow executing...
      │ (StepState.workflow_id set)
      │
      │ Sub-workflow completes all result steps
      │ HandleSubWorkflowStateUpdate() called
      ▼
  COMPLETED
      │
      │ Trigger next steps in parent
      ▼
Next steps → PENDING_INPUTS
```

### State Transition Rules

| Current State | Trigger | Next State | Notes |
|--------------|---------|------------|-------|
| PENDING_INPUTS | Dependencies met | EVENT_IN_PROGRESS | Event enqueued |
| EVENT_IN_PROGRESS | Event completes (no sub-workflow) | COMPLETED | Normal completion |
| EVENT_IN_PROGRESS | Event completes (with sub-workflow) | WORKFLOW_IN_PROGRESS | Sub-workflow started |
| WORKFLOW_IN_PROGRESS | Sub-workflow completes | COMPLETED | Parent step completes |
| COMPLETED | Any event | COMPLETED | Idempotent - ignored |

## Sub-Workflow Support

The state engine supports hierarchical workflow composition where a step can trigger a child workflow.

### Triggering a Sub-Workflow

**Method 1: By Configuration ID**
```protobuf
EventState {
  event_id: "evt-123"
  workflow_id: "parent-wf-456"
  step_id: 2
  workflow_cfg_id: "sub-workflow-config-id"
}
```

**Method 2: By Embedded Configuration**
```protobuf
EventState {
  event_id: "evt-123"
  workflow_id: "parent-wf-456"
  step_id: 2
  workflow_cfg: { /* full workflow definition */ }
}
```

### Parent-Child Relationship

```
┌─────────────────────────────┐
│   Parent Workflow           │
│   workflow_id: "parent-123" │
│                             │
│   Step 2:                   │
│   status: WORKFLOW_IN_PROGRESS
│   workflow_id: "child-456"  │◄─┐
└─────────────────────────────┘  │
                                  │ References
┌─────────────────────────────┐  │
│   Sub-Workflow              │  │
│   workflow_id: "child-456"  │──┘
│   parent_workflow_id: "parent-123"
│                             │
│   Steps: 1 → 2 → 3          │
│   result_step_ids: [3]      │
└─────────────────────────────┘
```

### Sub-Workflow Completion

When a sub-workflow completes, the parent workflow is notified:

```
1. Sub-workflow completes all result_step_ids
2. Call HandleSubWorkflowStateUpdate(subWorkflowId) on parent
3. Parent verifies:
   • Sub-workflow belongs to parent (parent_workflow_id check)
   • All result steps are COMPLETED
4. Parent finds step with matching workflow_id
5. Parent marks step COMPLETED
6. Parent triggers next steps
```

**API**: `HandleSubWorkflowStateUpdate()` handles sub-workflow completion

### Result Steps

The `result_step_ids` field defines which steps must complete for a workflow to be considered done:

- **Explicit List**: `result_step_ids: [2, 3]` - Both steps 2 and 3 must complete
- **Default (empty)**: Highest step ID is the result step
- **Use Case**: Parallel branches where multiple outputs are needed

## API Reference

### Core Operations

#### NewWorkflowState
```go
func NewWorkflowState(
    workflowCfg *configs.Workflow,
    params WorkflowStateParams,
) *WorkflowState
```
Creates a new workflow instance. Not persisted until `PersistState()` is called.

#### LoadWorkflowState
```go
func LoadWorkflowState(
    workflowId string,
    params WorkflowStateParams,
) (*WorkflowState, error)
```
Loads an existing workflow from storage.

#### HandleEventStateUpdate
```go
func (w *WorkflowState) HandleEventStateUpdate(
    eventState *model_pb.EventState,
) error
```
Main execution method. Processes event completion and advances workflow.

**Handles**:
- Regular step completion
- Sub-workflow triggering (if eventState.workflow is set)
- Sub-workflow completion (if step is WORKFLOW_IN_PROGRESS)

#### HandleSubWorkflowStateUpdate
```go
func (w *WorkflowState) HandleSubWorkflowStateUpdate(
    subWorkflowId string,
) error
```
Handles sub-workflow completion and updates parent workflow.

**Returns**:
- `nil` if sub-workflow fully completed (all result steps)
- `nil` if sub-workflow not ready (result steps incomplete)
- `error` if validation fails or persistence fails

#### PersistState
```go
func (w *WorkflowState) PersistState(
    intermediate bool,
) error
```
Saves workflow state to storage.

**Parameters**:
- `intermediate`: `true` for intermediate saves during multi-step operations
- `intermediate`: `false` for final saves after complete operations

### Helper Methods

#### getOrCreateStepState
```go
func (w *WorkflowState) getOrCreateStepState(
    stepID uint32,
) (*model_pb.StepState, error)
```
Lazy initialization of step states. Creates step state on first access.

#### getOrCreateWorkflow
```go
func (w *WorkflowState) getOrCreateWorkflow(
    eventState *model_pb.EventState,
) (string, error)
```
Creates a sub-workflow when EventState contains workflow configuration.

Returns sub-workflow ID or empty string if no workflow specified.

#### createAndEnqueueEventForStep
```go
func (w *WorkflowState) createAndEnqueueEventForStep(
    stepState *model_pb.StepState,
    eventTime int64,
) error
```
Creates and enqueues an event for a step that's ready to execute.

## Usage Examples

### Example 1: Create and Start a Workflow

```go
// Load workflow configuration
workflowCfg, err := configs.NewWorkflow(workflowProto)
if err != nil {
    return err
}

// Create dependencies
params := WorkflowStateParams{
    WorkflowModel:      workflowModel,
    EventModel:         eventModel,
    IdGenerator:        idGenerator,
    ConfigurationModel: configModel,
}

// Create new workflow instance
workflow := NewWorkflowState(workflowCfg, params)

// Persist the workflow
err = workflow.PersistState(false)
if err != nil {
    return err
}

// Create initial event for step 0 (entry point)
eventState := &model_pb.EventState{
    EventId:    idGenerator.Next(),
    WorkflowId: workflow.Proto().GetWorkflowId(),
    StepId:     0,  // Entry step
    Mtime:      time.Now().UnixMilli(),
}

// Start workflow execution
err = workflow.HandleEventStateUpdate(eventState)
```

### Example 2: Process Event Completion

```go
// Load workflow
workflow, err := LoadWorkflowState(workflowId, params)
if err != nil {
    return err
}

// Event processing completed - update workflow
eventState := &model_pb.EventState{
    EventId:    completedEventId,
    WorkflowId: workflowId,
    StepId:     completedStepId,
    Mtime:      time.Now().UnixMilli(),
}

err = workflow.HandleEventStateUpdate(eventState)
if err != nil {
    return err
}

// Workflow automatically:
// 1. Marks step as COMPLETED
// 2. Identifies next steps
// 3. Creates and enqueues events for next steps
// 4. Persists state
```

### Example 3: Trigger Sub-Workflow

```go
// Load parent workflow
parentWorkflow, err := LoadWorkflowState(parentWorkflowId, params)
if err != nil {
    return err
}

// Event with sub-workflow configuration
eventState := &model_pb.EventState{
    EventId:    eventId,
    WorkflowId: parentWorkflowId,
    StepId:     stepId,
    Mtime:      time.Now().UnixMilli(),
    // Trigger sub-workflow by configuration ID
    Workflow: &model_pb.EventState_WorkflowCfgId{
        WorkflowCfgId: "sub-workflow-config-id",
    },
}

err = parentWorkflow.HandleEventStateUpdate(eventState)
if err != nil {
    return err
}

// Parent workflow automatically:
// 1. Creates sub-workflow with parent_workflow_id set
// 2. Marks step as WORKFLOW_IN_PROGRESS
// 3. Sets step.workflow_id to sub-workflow ID
// 4. Persists state
// 5. Returns (waits for sub-workflow to complete)
```

### Example 4: Complete Sub-Workflow

```go
// Sub-workflow completed all result steps
// Load parent workflow
parentWorkflow, err := LoadWorkflowState(parentWorkflowId, params)
if err != nil {
    return err
}

// Notify parent of sub-workflow completion
err = parentWorkflow.HandleSubWorkflowStateUpdate(subWorkflowId)
if err != nil {
    return err
}

// Parent workflow automatically:
// 1. Verifies sub-workflow belongs to parent
// 2. Checks all result_step_ids are COMPLETED
// 3. Finds parent step referencing sub-workflow
// 4. Marks parent step as COMPLETED
// 5. Triggers next steps in parent workflow
// 6. Persists state
```

### Example 5: Check Workflow Status

```go
// Load workflow
workflow, err := LoadWorkflowState(workflowId, params)
if err != nil {
    return err
}

// Get workflow proto for inspection
proto := workflow.Proto()

// Check overall workflow state
fmt.Printf("Workflow ID: %s\n", proto.GetWorkflowId())
fmt.Printf("Created: %d\n", proto.Ctime)
fmt.Printf("Modified: %d\n", proto.Mtime)

// Check individual step states
for stepId, stepState := range proto.Steps {
    fmt.Printf("Step %d: %s\n", stepId, stepState.Status)
    if stepState.WorkflowId != "" {
        fmt.Printf("  Sub-workflow: %s\n", stepState.WorkflowId)
    }
}

// Check if workflow completed
// (all result steps must be COMPLETED)
workflowCfg := workflow.workflowCfg
resultStepIds := workflowCfg.ResultStepIds()
allComplete := true
for _, resultStepId := range resultStepIds {
    step := proto.Steps[resultStepId]
    if step == nil || step.Status != model_pb.StepState_COMPLETED {
        allComplete = false
        break
    }
}
```

## Thread Safety

### Concurrency Model

The `WorkflowState` uses a mutex-based concurrency model:

```go
type WorkflowState struct {
    mu sync.Mutex  // Protects all state modifications
    // ... other fields
}
```

### Thread-Safe Methods

All public methods that modify state acquire the mutex:

- `HandleEventStateUpdate()` - Lock acquired at start
- `HandleSubWorkflowStateUpdate()` - Lock acquired at start

**Guarantees**:
- ✅ Only one state update processes at a time
- ✅ State remains consistent across concurrent calls
- ✅ No race conditions when multiple events complete simultaneously

### Safe Concurrent Usage

```go
var wg sync.WaitGroup
workflow := LoadWorkflowState(workflowId, params)

// Multiple goroutines can safely call HandleEventStateUpdate
for _, eventState := range completedEvents {
    wg.Add(1)
    go func(es *model_pb.EventState) {
        defer wg.Done()
        err := workflow.HandleEventStateUpdate(es)
        if err != nil {
            log.Errorf("Failed to process event: %v", err)
        }
    }(eventState)
}

wg.Wait()
```

**Note**: While concurrent calls are safe, they are serialized internally. For high-throughput scenarios, consider using separate `WorkflowState` instances per workflow.

## Design Principles

### 1. Idempotent Operations

Event processing is idempotent - processing the same event multiple times has no additional effect:

```go
if stepState.Status == model_pb.StepState_COMPLETED {
    // Already completed - return success without changes
    return nil
}
```

### 2. Lazy Initialization

Step states are created on-demand when first accessed, reducing memory overhead:

```go
func (w *WorkflowState) getOrCreateStepState(stepID uint32) (*model_pb.StepState, error) {
    if exists := w.proto.Steps[stepID]; exists {
        return exists, nil
    }
    // Create new step state...
}
```

### 3. Durable State

All state changes are persisted before returning success:

```go
// Persist after each next step is enqueued
err = w.PersistState(false)  // Intermediate

// Persist final state after completion
err = w.PersistState(true)   // Final
```

### 4. Event-Driven Architecture

Workflows progress through events, not polling:

```
Event Completes → HandleEventStateUpdate() → Next Steps Enqueued
```

### 5. Separation of Concerns

- **State Engine**: Manages execution state and progression
- **Event Model**: Handles event persistence and delivery
- **Workflow Config**: Defines workflow structure and dependencies
- **Processors**: Execute step business logic (external)

## Error Handling

### Validation Errors

```go
// Workflow ID mismatch
if w.proto.GetWorkflowId() != workflowID {
    return fmt.Errorf("workflow ID mismatch")
}

// Step not in expected state
if stepState.Status != model_pb.StepState_EVENT_IN_PROGRESS {
    return fmt.Errorf("step not in progress")
}
```

### Recovery Strategies

1. **Idempotent Retries**: Re-process events on failure
2. **State Inspection**: Load workflow and check step states
3. **Manual Intervention**: Use Proto() to inspect and potentially modify state
4. **Sub-Workflow Retry**: Re-call HandleSubWorkflowStateUpdate() if sub-workflow wasn't ready

## Performance Considerations

### Memory

- Step states created lazily (not all at once)
- Proto messages are lightweight
- Single workflow instance per workflow ID

### Storage

- Intermediate and final persistence flags
- Consider batching persistence in high-throughput scenarios
- Implement appropriate storage backend (memory, database, etc.)

### Concurrency

- Mutex serializes updates to single workflow
- Scale horizontally by sharding workflows
- Each workflow can be processed independently

## Related Components

### Proto Definitions

- `proto/model/workflow.proto` - Workflow and Step definitions
- `proto/model/states.proto` - WorkflowState, StepState, EventState, Event
- `proto/model/steps.proto` - Step structure
- `proto/model/processor.proto` - Processor definitions

### Go Packages

- `go/configs` - Workflow configuration parsing and management
- `go/model` - Interface definitions for persistence and event management
- `go/state_engine` - This package - state management implementation

## References

- [workflow.go](workflow.go) - Main implementation
- [workflow_test.go](workflow_test.go) - Comprehensive test suite
- [Proto Definitions](../../proto/model/) - Data model definitions
