// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package wolveflow_memory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/server"
	"github.com/wolveflake/wolveflow/go/triggers"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"

	"google.golang.org/protobuf/types/known/structpb"
)

// createTestWorkflowProto creates a simple workflow configuration for testing: step 0 -> step 1 -> step 2
func createTestWorkflowProto(lambdaBaseURL string) *model_pb.Workflow {
	return &model_pb.Workflow{
		Id:          "test-workflow-001",
		Name:        "simple_sequential_workflow",
		Description: "A simple workflow with sequential steps for testing",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "step_one",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{
									{Url: lambdaBaseURL + "/step1"},
								},
							},
						},
					},
				},
			},
			{
				Id:     2,
				Name:   "step_two",
				Inputs: []uint32{1},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{
									{Url: lambdaBaseURL + "/step2"},
								},
							},
						},
					},
				},
			},
		},
	}
}

// lambdaInvocation records a single lambda call
type lambdaInvocation struct {
	StepID    int
	Payload   map[string]interface{}
	Timestamp time.Time
}

// mockLambdaServer tracks lambda invocations and provides responses
type mockLambdaServer struct {
	mu          sync.Mutex
	invocations []lambdaInvocation
	server      *httptest.Server
}

// newMockLambdaServer creates a mock lambda server that echoes back with step info
func newMockLambdaServer(t *testing.T) *mockLambdaServer {
	mock := &mockLambdaServer{
		invocations: make([]lambdaInvocation, 0),
	}

	mux := http.NewServeMux()

	// Handler for step 1
	mux.HandleFunc("/step1", func(w http.ResponseWriter, r *http.Request) {
		mock.handleLambdaCall(t, w, r, 1)
	})

	// Handler for step 2
	mux.HandleFunc("/step2", func(w http.ResponseWriter, r *http.Request) {
		mock.handleLambdaCall(t, w, r, 2)
	})

	mock.server = httptest.NewServer(mux)
	return mock
}

func (m *mockLambdaServer) handleLambdaCall(t *testing.T, w http.ResponseWriter, r *http.Request, stepID int) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Logf("Failed to read request body for step %d: %v", stepID, err)
		http.Error(w, "failed to read body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Logf("Failed to parse JSON for step %d: %v", stepID, err)
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}

	m.mu.Lock()
	m.invocations = append(m.invocations, lambdaInvocation{
		StepID:    stepID,
		Payload:   payload,
		Timestamp: time.Now(),
	})
	m.mu.Unlock()

	t.Logf("Lambda step %d received payload: %+v", stepID, payload)

	// Return a simple JSON response
	response := map[string]interface{}{
		"status":  "success",
		"step_id": stepID,
		"message": fmt.Sprintf("Step %d processed successfully", stepID),
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func (m *mockLambdaServer) URL() string {
	return m.server.URL
}

func (m *mockLambdaServer) Close() {
	m.server.Close()
}

func (m *mockLambdaServer) GetInvocations() []lambdaInvocation {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]lambdaInvocation, len(m.invocations))
	copy(result, m.invocations)
	return result
}

func (m *mockLambdaServer) WaitForInvocations(count int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		current := len(m.invocations)
		m.mu.Unlock()
		if current >= count {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// TestHTTPTriggerWorkflow tests the full workflow trigger via HTTP REST API
func TestHTTPTriggerWorkflow(t *testing.T) {
	ctx, cancel := context.WithTimeout(auth.TestContext("test-org", "test-user"), 30*time.Second)
	defer cancel()

	// Create mock lambda server
	mockLambda := newMockLambdaServer(t)
	defer mockLambda.Close()

	// Start the composite server
	srv, err := server.NewCompositeServer(ctx, server.Params{
		GrpcPort: 0, // Use ephemeral port
		HttpPort: 0, // Use ephemeral port
		Id:       "test-wolveflow-memory",
	})
	require.NoError(t, err)
	defer srv.Stop()

	// Create wolveflow memory service
	service, err := NewWolveflowMemoryService(ctx, WolveflowMemoryServiceParams{
		Server:                         srv,
		HTTPClient:                     http.DefaultClient,
		AllowUnverifiedIdentityHeaders: true,
	})
	require.NoError(t, err)
	defer service.Close()

	// Start server in background
	go func() {
		srv.Serve()
	}()

	// Give server time to start
	time.Sleep(200 * time.Millisecond)

	httpAddr := srv.HttpAddrPort()
	t.Logf("HTTP server started at: %s", httpAddr)

	// Create trigger request JSON with inline workflow configuration
	// Note: "id" is omitted - it should be auto-generated by the frontend
	reqBody := []byte(fmt.Sprintf(`{
		"entrypoint": {"initial_data": "test_value"},
		"workflowCfg": {
			"name": "simple_sequential_workflow",
			"description": "A simple workflow with sequential steps for testing",
			"steps": [
				{
					"id": 1,
					"name": "step_one",
					"inputs": [0],
					"processor": {
						"http": {"lambdas": [{"url": "%s/step1"}]}
					}
				},
				{
					"id": 2,
					"name": "step_two",
					"inputs": [1],
					"processor": {
						"http": {"lambdas": [{"url": "%s/step2"}]}
					}
				}
			]
		}
	}`, mockLambda.URL(), mockLambda.URL()))

	// Send HTTP POST request to trigger workflow
	triggerURL := fmt.Sprintf("http://%s/v1/workflows/trigger", httpAddr)
	t.Logf("Triggering workflow at: %s", triggerURL)

	triggerReq, err := http.NewRequest("POST", triggerURL, bytes.NewReader(reqBody))
	require.NoError(t, err)
	triggerReq.Header.Set("Content-Type", "application/json")
	triggerReq.Header.Set("wolveflow-x-org-id", "test-org")
	triggerReq.Header.Set("wolveflow-x-user-id", "test-user")
	triggerReq.Header.Set("wolveflow-x-org-role", "admin")
	resp, err := http.DefaultClient.Do(triggerReq)
	require.NoError(t, err)
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	t.Logf("Trigger response status: %d, body: %s", resp.StatusCode, string(respBody))

	require.Equal(t, http.StatusOK, resp.StatusCode, "Expected 200 OK, got %d: %s", resp.StatusCode, string(respBody))

	// Parse response
	var triggerResp map[string]interface{}
	err = json.Unmarshal(respBody, &triggerResp)
	require.NoError(t, err)

	workflowId, ok := triggerResp["workflowId"].(string)
	require.True(t, ok, "Response should contain workflowId")
	require.NotEmpty(t, workflowId)
	t.Logf("Created workflow with ID: %s", workflowId)

	// Wait for lambda invocations (step 1 should be triggered immediately)
	t.Log("Waiting for lambda invocations...")
	if !mockLambda.WaitForInvocations(1, 5*time.Second) {
		t.Log("Timeout waiting for step 1 lambda invocation")
	}

	// Wait for step 2 to be triggered
	if !mockLambda.WaitForInvocations(2, 10*time.Second) {
		t.Log("Timeout waiting for step 2 lambda invocation")
	}

	// Verify lambda invocations
	invocations := mockLambda.GetInvocations()
	t.Logf("Total lambda invocations: %d", len(invocations))

	for i, inv := range invocations {
		t.Logf("Invocation %d: Step %d at %v", i+1, inv.StepID, inv.Timestamp)
	}

	// Verify that at least step 1 was triggered
	require.GreaterOrEqual(t, len(invocations), 1, "At least step 1 should be triggered")
	assert.Equal(t, 1, invocations[0].StepID, "First invocation should be step 1")

	// Query workflow state via HTTP
	stateURL := fmt.Sprintf("http://%s/v1/workflow/state/%s", httpAddr, workflowId)
	t.Logf("Querying workflow state at: %s", stateURL)

	stateReq, err := http.NewRequest("GET", stateURL, nil)
	require.NoError(t, err)
	stateReq.Header.Set("wolveflow-x-org-id", "test-org")
	stateReq.Header.Set("wolveflow-x-user-id", "test-user")
	stateReq.Header.Set("wolveflow-x-org-role", "admin")
	stateResp, err := http.DefaultClient.Do(stateReq)
	if err != nil {
		t.Logf("Failed to get workflow state: %v", err)
	} else {
		defer stateResp.Body.Close()
		stateBody, _ := io.ReadAll(stateResp.Body)
		t.Logf("Workflow state response: %s", string(stateBody))
	}

	t.Log("TestHTTPTriggerWorkflow completed")
}

// TestHTTPTriggerWorkflowValidatesStepTransitions validates step transitions happen in correct order
func TestHTTPTriggerWorkflowValidatesStepTransitions(t *testing.T) {
	ctx, cancel := context.WithTimeout(auth.TestContext("test-org", "test-user"), 30*time.Second)
	defer cancel()

	// Track step transitions
	var transitionsMu sync.Mutex
	transitions := make([]int, 0)

	// Create custom mock server that tracks transitions
	mux := http.NewServeMux()
	mux.HandleFunc("/step1", func(w http.ResponseWriter, r *http.Request) {
		transitionsMu.Lock()
		transitions = append(transitions, 1)
		transitionsMu.Unlock()
		t.Log("Step 1 lambda called")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"step": 1, "status": "done"})
	})
	mux.HandleFunc("/step2", func(w http.ResponseWriter, r *http.Request) {
		transitionsMu.Lock()
		transitions = append(transitions, 2)
		transitionsMu.Unlock()
		t.Log("Step 2 lambda called")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"step": 2, "status": "done"})
	})

	mockServer := httptest.NewServer(mux)
	defer mockServer.Close()

	// Start server
	srv, err := server.NewCompositeServer(ctx, server.Params{
		GrpcPort: 0,
		HttpPort: 0,
		Id:       "test-transitions",
	})
	require.NoError(t, err)
	defer srv.Stop()

	service, err := NewWolveflowMemoryService(ctx, WolveflowMemoryServiceParams{
		Server:                         srv,
		HTTPClient:                     http.DefaultClient,
		AllowUnverifiedIdentityHeaders: true,
	})
	require.NoError(t, err)
	defer service.Close()

	go srv.Serve()
	time.Sleep(200 * time.Millisecond)

	// Trigger workflow JSON request
	reqBody := []byte(fmt.Sprintf(`{
		"entrypoint": {"test": true},
		"workflowCfg": {
			"id": "test-workflow-001",
			"name": "simple_sequential_workflow",
			"steps": [
				{"id": 1, "name": "step_one", "inputs": [0], "processor": {"http": {"lambdas": [{"url": "%s/step1"}]}}},
				{"id": 2, "name": "step_two", "inputs": [1], "processor": {"http": {"lambdas": [{"url": "%s/step2"}]}}}
			]
		}
	}`, mockServer.URL, mockServer.URL))

	triggerURL := fmt.Sprintf("http://%s/v1/workflows/trigger", srv.HttpAddrPort())
	triggerReq, err := http.NewRequest("POST", triggerURL, bytes.NewReader(reqBody))
	require.NoError(t, err)
	triggerReq.Header.Set("Content-Type", "application/json")
	triggerReq.Header.Set("wolveflow-x-org-id", "test-org")
	triggerReq.Header.Set("wolveflow-x-user-id", "test-user")
	triggerReq.Header.Set("wolveflow-x-org-role", "admin")
	resp, err := http.DefaultClient.Do(triggerReq)
	require.NoError(t, err)
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	require.Equal(t, http.StatusOK, resp.StatusCode, "Trigger failed: %s", string(respBody))

	// Wait for both steps to complete
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		transitionsMu.Lock()
		count := len(transitions)
		transitionsMu.Unlock()
		if count >= 2 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Verify transitions
	transitionsMu.Lock()
	t.Logf("Recorded transitions: %v", transitions)
	currentTransitions := make([]int, len(transitions))
	copy(currentTransitions, transitions)
	transitionsMu.Unlock()

	// Step 0 is entry (implicit), verify at least step 1 was triggered
	require.GreaterOrEqual(t, len(currentTransitions), 1, "At least step 1 should have been triggered")
	assert.Equal(t, 1, currentTransitions[0], "First transition should be step 1")
	t.Log("Step 1 triggered successfully via HTTP REST API")
}

// TestHTTPTriggerWorkflowWithConfigID tests triggering workflow using pre-stored configuration ID
func TestHTTPTriggerWorkflowWithConfigID(t *testing.T) {
	ctx, cancel := context.WithTimeout(auth.TestContext("test-org", "test-user"), 30*time.Second)
	defer cancel()

	mockLambda := newMockLambdaServer(t)
	defer mockLambda.Close()

	// Create workflow config proto
	workflowCfg := createTestWorkflowProto(mockLambda.URL())

	srv, err := server.NewCompositeServer(ctx, server.Params{
		GrpcPort: 0,
		HttpPort: 0,
		Id:       "test-config-id",
	})
	require.NoError(t, err)
	defer srv.Stop()

	service, err := NewWolveflowMemoryService(ctx, WolveflowMemoryServiceParams{
		Server:                         srv,
		HTTPClient:                     http.DefaultClient,
		AllowUnverifiedIdentityHeaders: true,
	})
	require.NoError(t, err)
	defer service.Close()

	go srv.Serve()
	time.Sleep(200 * time.Millisecond)

	// Pre-store the workflow configuration
	configStore := service.GetConfigurationStore()
	_, err = configStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowCfg,
	})
	require.NoError(t, err)
	t.Logf("Pre-stored workflow configuration with ID: %s", workflowCfg.Id)

	// Trigger workflow using config ID instead of inline config
	reqBody := []byte(fmt.Sprintf(`{
		"entrypoint": {"test": "config_id_test"},
		"workflowCfgId": "%s"
	}`, workflowCfg.Id))

	triggerURL := fmt.Sprintf("http://%s/v1/workflows/trigger", srv.HttpAddrPort())
	triggerReq, err := http.NewRequest("POST", triggerURL, bytes.NewReader(reqBody))
	require.NoError(t, err)
	triggerReq.Header.Set("Content-Type", "application/json")
	triggerReq.Header.Set("wolveflow-x-org-id", "test-org")
	triggerReq.Header.Set("wolveflow-x-user-id", "test-user")
	triggerReq.Header.Set("wolveflow-x-org-role", "admin")
	resp, err := http.DefaultClient.Do(triggerReq)
	require.NoError(t, err)
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	t.Logf("Trigger response: %s", string(respBody))
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var triggerResp map[string]interface{}
	require.NoError(t, json.Unmarshal(respBody, &triggerResp))
	workflowId := triggerResp["workflowId"].(string)
	require.NotEmpty(t, workflowId)

	t.Logf("Successfully triggered workflow %s using config ID %s", workflowId, workflowCfg.Id)

	// Wait for lambda invocation
	mockLambda.WaitForInvocations(1, 5*time.Second)
	invocations := mockLambda.GetInvocations()
	assert.GreaterOrEqual(t, len(invocations), 1, "At least step 1 should be triggered")
}

// TestHTTPTriggerWorkflowWithSubWorkflow tests a workflow where a lambda returns a sub-workflow configuration.
// The parent workflow's step 1 lambda returns a response containing "wolveflow.workflow_cfg" which triggers
// a sub-workflow execution.
func TestHTTPTriggerWorkflowWithSubWorkflow(t *testing.T) {
	ctx, cancel := context.WithTimeout(auth.TestContext("test-org", "test-user"), 30*time.Second)
	defer cancel()

	// Track invocations from both parent and sub-workflow lambdas
	var invocationsMu sync.Mutex
	invocations := make([]string, 0)

	// Use a pointer to store the mock server URL for use in handlers
	var mockServerURL string

	mux := http.NewServeMux()

	// Parent workflow step 1 - returns a response with sub-workflow config
	mux.HandleFunc("/parent-step1", func(w http.ResponseWriter, r *http.Request) {
		invocationsMu.Lock()
		invocations = append(invocations, "parent-step1")
		invocationsMu.Unlock()
		t.Log("Parent workflow step 1 lambda called - returning sub-workflow config")

		// Return response with inline sub-workflow configuration
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "success",
			"message": "Parent step 1 completed, triggering sub-workflow",
			"wolveflow": map[string]interface{}{
				"workflow_cfg": map[string]interface{}{
					"name":        "dynamic-sub-workflow",
					"description": "Sub-workflow triggered by parent step 1",
					"steps": []map[string]interface{}{
						{
							"id":     1,
							"name":   "sub_step_1",
							"inputs": []int{0},
							"processor": map[string]interface{}{
								"http": map[string]interface{}{
									"lambdas": []map[string]interface{}{
										{"url": mockServerURL + "/sub-step1"},
									},
								},
							},
						},
					},
				},
			},
		})
	})

	// Parent workflow step 2 (depends on step 1 completing)
	mux.HandleFunc("/parent-step2", func(w http.ResponseWriter, r *http.Request) {
		invocationsMu.Lock()
		invocations = append(invocations, "parent-step2")
		invocationsMu.Unlock()
		t.Log("Parent workflow step 2 lambda called")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"status": "parent step 2 done"})
	})

	// Sub-workflow step 1
	mux.HandleFunc("/sub-step1", func(w http.ResponseWriter, r *http.Request) {
		invocationsMu.Lock()
		invocations = append(invocations, "sub-step1")
		invocationsMu.Unlock()
		t.Log("Sub-workflow step 1 lambda called")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"status": "sub-workflow step 1 done"})
	})

	mockServer := httptest.NewServer(mux)
	defer mockServer.Close()
	mockServerURL = mockServer.URL

	// Start wolveflow server
	srv, err := server.NewCompositeServer(ctx, server.Params{
		GrpcPort: 0,
		HttpPort: 0,
		Id:       "test-sub-workflow",
	})
	require.NoError(t, err)
	defer srv.Stop()

	service, err := NewWolveflowMemoryService(ctx, WolveflowMemoryServiceParams{
		Server:                         srv,
		HTTPClient:                     http.DefaultClient,
		AllowUnverifiedIdentityHeaders: true,
	})
	require.NoError(t, err)
	defer service.Close()

	go srv.Serve()
	time.Sleep(200 * time.Millisecond)

	// Trigger parent workflow via HTTP
	reqBody := []byte(fmt.Sprintf(`{
		"entrypoint": {"trigger": "sub-workflow-test"},
		"workflowCfg": {
			"name": "parent-workflow",
			"description": "Parent workflow that triggers sub-workflow",
			"steps": [
				{
					"id": 1,
					"name": "parent_step_1",
					"inputs": [0],
					"processor": {
						"http": {"lambdas": [{"url": "%s/parent-step1"}]}
					}
				},
				{
					"id": 2,
					"name": "parent_step_2",
					"inputs": [1],
					"processor": {
						"http": {"lambdas": [{"url": "%s/parent-step2"}]}
					}
				}
			]
		}
	}`, mockServer.URL, mockServer.URL))

	triggerURL := fmt.Sprintf("http://%s/v1/workflows/trigger", srv.HttpAddrPort())
	triggerReq, err := http.NewRequest("POST", triggerURL, bytes.NewReader(reqBody))
	require.NoError(t, err)
	triggerReq.Header.Set("Content-Type", "application/json")
	triggerReq.Header.Set("wolveflow-x-org-id", "test-org")
	triggerReq.Header.Set("wolveflow-x-user-id", "test-user")
	triggerReq.Header.Set("wolveflow-x-org-role", "admin")
	resp, err := http.DefaultClient.Do(triggerReq)
	require.NoError(t, err)
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	t.Logf("Trigger response: %s", string(respBody))
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var triggerResp map[string]interface{}
	require.NoError(t, json.Unmarshal(respBody, &triggerResp))
	parentWorkflowId := triggerResp["workflowId"].(string)
	require.NotEmpty(t, parentWorkflowId)
	t.Logf("Triggered parent workflow with ID: %s", parentWorkflowId)

	// Wait for invocations - we expect parent-step1, then sub-step1
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		invocationsMu.Lock()
		count := len(invocations)
		invocationsMu.Unlock()
		// We expect at least parent-step1 and sub-step1
		if count >= 2 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Log and verify invocations
	invocationsMu.Lock()
	t.Logf("Recorded invocations: %v", invocations)
	currentInvocations := make([]string, len(invocations))
	copy(currentInvocations, invocations)
	invocationsMu.Unlock()

	// Verify parent step 1 was called first
	require.GreaterOrEqual(t, len(currentInvocations), 1, "At least parent step 1 should be called")
	assert.Equal(t, "parent-step1", currentInvocations[0], "First invocation should be parent-step1")

	// Check if sub-workflow step was triggered
	subWorkflowTriggered := false
	for _, inv := range currentInvocations {
		if inv == "sub-step1" {
			subWorkflowTriggered = true
			break
		}
	}
	assert.True(t, subWorkflowTriggered, "Sub-workflow step 1 should be triggered by lambda response")

	t.Logf("Successfully demonstrated sub-workflow execution: parent step returned workflow_cfg and sub-workflow was triggered")
}

// TestHTTPTriggerWorkflowWithStaticSubWorkflow tests a workflow where a step has a static workflow_cfg_id
// that references a pre-stored sub-workflow configuration. This demonstrates the static sub-workflow feature
// where the entire workflow graph is defined upfront in configuration, not dynamically by lambda responses.
func TestHTTPTriggerWorkflowWithStaticSubWorkflow(t *testing.T) {
	ctx, cancel := context.WithTimeout(auth.TestContext("test-org", "test-user"), 30*time.Second)
	defer cancel()

	// Track invocations from both parent and sub-workflow lambdas
	var invocationsMu sync.Mutex
	invocations := make([]string, 0)

	mux := http.NewServeMux()

	// Parent workflow step 1 - does NOT return any sub-workflow config
	// The sub-workflow should be triggered by the static workflow_cfg_id in step config
	mux.HandleFunc("/parent-step1", func(w http.ResponseWriter, r *http.Request) {
		invocationsMu.Lock()
		invocations = append(invocations, "parent-step1")
		invocationsMu.Unlock()
		t.Log("Parent workflow step 1 lambda called - NOT returning any sub-workflow config")

		// Return simple response without any wolveflow.workflow_cfg
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "success",
			"message": "Parent step 1 completed",
		})
	})

	// Parent workflow step 2 (depends on step 1 and sub-workflow completing)
	mux.HandleFunc("/parent-step2", func(w http.ResponseWriter, r *http.Request) {
		invocationsMu.Lock()
		invocations = append(invocations, "parent-step2")
		invocationsMu.Unlock()
		t.Log("Parent workflow step 2 lambda called")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"status": "parent step 2 done"})
	})

	// Sub-workflow step 1
	mux.HandleFunc("/sub-step1", func(w http.ResponseWriter, r *http.Request) {
		invocationsMu.Lock()
		invocations = append(invocations, "sub-step1")
		invocationsMu.Unlock()
		t.Log("Sub-workflow step 1 lambda called")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"status": "sub-workflow step 1 done"})
	})

	mockServer := httptest.NewServer(mux)
	defer mockServer.Close()

	// Start wolveflow server
	srv, err := server.NewCompositeServer(ctx, server.Params{
		GrpcPort: 0,
		HttpPort: 0,
		Id:       "test-static-sub-workflow",
	})
	require.NoError(t, err)
	defer srv.Stop()

	service, err := NewWolveflowMemoryService(ctx, WolveflowMemoryServiceParams{
		Server:                         srv,
		HTTPClient:                     http.DefaultClient,
		AllowUnverifiedIdentityHeaders: true,
	})
	require.NoError(t, err)
	defer service.Close()

	go srv.Serve()
	time.Sleep(200 * time.Millisecond)

	// Pre-store sub-workflow configuration
	subWorkflowCfg := &model_pb.Workflow{
		Id:          "static-sub-workflow-config",
		Name:        "static-sub-workflow",
		Description: "Pre-stored sub-workflow configuration",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "sub_step_1",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{
									{Url: mockServer.URL + "/sub-step1"},
								},
							},
						},
					},
				},
			},
		},
	}

	configStore := service.GetConfigurationStore()
	_, err = configStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: subWorkflowCfg,
	})
	require.NoError(t, err)
	t.Logf("Pre-stored sub-workflow configuration with ID: %s", subWorkflowCfg.Id)

	// Pre-store parent workflow configuration with static sub-workflow reference
	parentWorkflowCfg := &model_pb.Workflow{
		Id:          "static-parent-workflow-config",
		Name:        "static-parent-workflow",
		Description: "Parent workflow with static sub-workflow reference",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "parent_step_1",
				Inputs: []uint32{0},
				SubWorkflow: &model_pb.Step_WorkflowCfgId{
					WorkflowCfgId: "static-sub-workflow-config", // Static reference to pre-stored sub-workflow
				},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{
									{Url: mockServer.URL + "/parent-step1"},
								},
							},
						},
					},
				},
			},
			{
				Id:     2,
				Name:   "parent_step_2",
				Inputs: []uint32{1},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{
									{Url: mockServer.URL + "/parent-step2"},
								},
							},
						},
					},
				},
			},
		},
	}

	_, err = configStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: parentWorkflowCfg,
	})
	require.NoError(t, err)
	t.Logf("Pre-stored parent workflow configuration with ID: %s", parentWorkflowCfg.Id)

	// Trigger parent workflow via HTTP using pre-stored config ID
	// Note: The entire workflow graph is statically defined - no inline config needed
	reqBody := []byte(fmt.Sprintf(`{
		"entrypoint": {"trigger": "static-sub-workflow-test"},
		"workflowCfgId": "%s"
	}`, parentWorkflowCfg.Id))

	triggerURL := fmt.Sprintf("http://%s/v1/workflows/trigger", srv.HttpAddrPort())
	triggerReq, err := http.NewRequest("POST", triggerURL, bytes.NewReader(reqBody))
	require.NoError(t, err)
	triggerReq.Header.Set("Content-Type", "application/json")
	triggerReq.Header.Set("wolveflow-x-org-id", "test-org")
	triggerReq.Header.Set("wolveflow-x-user-id", "test-user")
	triggerReq.Header.Set("wolveflow-x-org-role", "admin")
	resp, err := http.DefaultClient.Do(triggerReq)
	require.NoError(t, err)
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	t.Logf("Trigger response: %s", string(respBody))
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var triggerResp map[string]interface{}
	require.NoError(t, json.Unmarshal(respBody, &triggerResp))
	parentWorkflowId := triggerResp["workflowId"].(string)
	require.NotEmpty(t, parentWorkflowId)
	t.Logf("Triggered parent workflow with ID: %s", parentWorkflowId)

	// Wait for invocations - we expect parent-step1, then sub-step1, then parent-step2
	// (parent-step2 is triggered after sub-workflow completes via automatic parent notification)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		invocationsMu.Lock()
		count := len(invocations)
		invocationsMu.Unlock()
		// We expect parent-step1, sub-step1, and parent-step2 (after sub-workflow completes)
		if count >= 3 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Log and verify invocations
	invocationsMu.Lock()
	t.Logf("Recorded invocations: %v", invocations)
	currentInvocations := make([]string, len(invocations))
	copy(currentInvocations, invocations)
	invocationsMu.Unlock()

	// Verify parent step 1 was called exactly once
	parentStep1Count := 0
	for _, inv := range currentInvocations {
		if inv == "parent-step1" {
			parentStep1Count++
		}
	}
	assert.Equal(t, 1, parentStep1Count, "Parent step 1 should be called exactly once")

	// Verify sub-workflow step 1 was called exactly once
	subStep1Count := 0
	for _, inv := range currentInvocations {
		if inv == "sub-step1" {
			subStep1Count++
		}
	}
	assert.Equal(t, 1, subStep1Count, "Sub-workflow step 1 should be called exactly once")

	// Verify parent step 2 was called exactly once (triggered after sub-workflow completes)
	parentStep2Count := 0
	for _, inv := range currentInvocations {
		if inv == "parent-step2" {
			parentStep2Count++
		}
	}
	assert.Equal(t, 1, parentStep2Count, "Parent step 2 should be called exactly once after sub-workflow completes")

	// Verify the order: parent-step1 -> sub-step1 -> parent-step2
	require.Equal(t, 3, len(currentInvocations), "Expected exactly 3 invocations: parent-step1, sub-step1, and parent-step2")
	assert.Equal(t, "parent-step1", currentInvocations[0], "First invocation should be parent-step1")
	assert.Equal(t, "sub-step1", currentInvocations[1], "Second invocation should be sub-step1")
	assert.Equal(t, "parent-step2", currentInvocations[2], "Third invocation should be parent-step2")

	// Verify only one sub-workflow was created by checking workflow states
	workflowStateStore := service.GetWorkflowStateStore()

	// Get parent workflow state to find the sub-workflow ID
	parentStateResp, err := workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: parentWorkflowId,
	})
	require.NoError(t, err)
	parentState := parentStateResp.GetWorkflowState()
	require.NotNil(t, parentState)

	// Parent step 1 should have a sub-workflow ID
	parentStep1State := parentState.Steps[1]
	require.NotNil(t, parentStep1State, "Parent step 1 state should exist")
	subWorkflowId := parentStep1State.GetWorkflowId()
	require.NotEmpty(t, subWorkflowId, "Parent step 1 should have triggered a sub-workflow")
	t.Logf("Sub-workflow ID: %s", subWorkflowId)

	// Verify the sub-workflow exists and uses the correct configuration
	subWorkflowResp, err := workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: subWorkflowId,
	})
	require.NoError(t, err)
	subWorkflowState := subWorkflowResp.GetWorkflowState()
	require.NotNil(t, subWorkflowState)

	// Verify sub-workflow uses the static-sub-workflow-config
	assert.Equal(t, "static-sub-workflow-config", subWorkflowState.GetWorkflowCfgId(),
		"Sub-workflow should use the static sub-workflow configuration")

	// Verify sub-workflow's parent is the parent workflow
	assert.Equal(t, parentWorkflowId, subWorkflowState.GetParentWorkflowId(),
		"Sub-workflow's parent should be the parent workflow")

	// Verify sub-workflow step 1 does NOT have another sub-workflow (no nested sub-workflows)
	subStep1State := subWorkflowState.Steps[1]
	require.NotNil(t, subStep1State, "Sub-workflow step 1 state should exist")
	assert.Empty(t, subStep1State.GetWorkflowId(),
		"Sub-workflow step 1 should NOT have triggered another sub-workflow")

	t.Logf("Successfully demonstrated STATIC sub-workflow execution: step has workflow_cfg_id and sub-workflow was triggered without lambda returning any workflow config")
}

// TestSlackChallengeHandler tests that Slack URL verification challenges are handled end-to-end
// through the wolveflow_memory HTTP router via the WebhookHandler.
func TestSlackChallengeHandler(t *testing.T) {
	ctx, cancel := context.WithTimeout(auth.TestContext("test-org", "test-user"), 30*time.Second)
	defer cancel()

	// Start the composite server
	srv, err := server.NewCompositeServer(ctx, server.Params{
		GrpcPort: 0,
		HttpPort: 0,
		Id:       "test-slack-challenge",
	})
	require.NoError(t, err)
	defer srv.Stop()

	// Create wolveflow memory service with an initial Slack trigger
	slackConfigValues, _ := structpb.NewStruct(map[string]interface{}{
		"signing_secret": "test-signing-secret",
	})
	slackTrigger := &triggers_pb.Trigger{
		TriggerId: "slack-test-trigger",
		Name:      "Test Slack Trigger",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_SLACK,
		Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
		Tenant:    &model_pb.TenantInfo{OrgId: "test-org", UserId: "test-user"},
		Config: &triggers_pb.Trigger_SlackConfig{
			SlackConfig: &triggers_pb.SlackTriggerConfig{
				EventTypes: []string{"app_mention"},
				UrlPath:    "/slack/test-events",
			},
		},
		ConfigurationValues: slackConfigValues,
		Workflow: &triggers_pb.Trigger_WorkflowCfgId{
			WorkflowCfgId: "dummy-workflow",
		},
	}

	service, err := NewWolveflowMemoryService(ctx, WolveflowMemoryServiceParams{
		Server:                         srv,
		AllowUnverifiedIdentityHeaders: true,
		Triggers: triggers.TriggerServiceParams{
			InitialTriggers: []*triggers_pb.Trigger{slackTrigger},
		},
	})
	require.NoError(t, err)
	defer service.Close()

	// Start server in background
	go func() {
		srv.Serve()
	}()
	time.Sleep(200 * time.Millisecond)

	httpAddr := srv.HttpAddrPort()
	t.Logf("HTTP server started at: %s", httpAddr)

	// Send Slack URL verification challenge
	challengeBody := []byte(`{"type": "url_verification", "challenge": "test-challenge-token", "token": "deprecated"}`)
	challengeURL := fmt.Sprintf("http://%s/v1/hooks/test-org/slack/test-events", httpAddr)
	t.Logf("Sending Slack challenge to: %s", challengeURL)

	challengeReq, err := http.NewRequest("POST", challengeURL, bytes.NewReader(challengeBody))
	require.NoError(t, err)
	challengeReq.Header.Set("Content-Type", "application/json")
	challengeReq.Header.Set("wolveflow-x-org-id", "test-org")
	challengeReq.Header.Set("wolveflow-x-user-id", "test-user")
	challengeReq.Header.Set("wolveflow-x-org-role", "admin")
	resp, err := http.DefaultClient.Do(challengeReq)
	require.NoError(t, err)
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	t.Logf("Challenge response status: %d, body: %s", resp.StatusCode, string(respBody))

	// Assert 200 OK
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	// Assert response contains the challenge token
	var challengeResp map[string]interface{}
	err = json.Unmarshal(respBody, &challengeResp)
	require.NoError(t, err)
	assert.Equal(t, "test-challenge-token", challengeResp["challenge"])

	t.Log("TestSlackChallengeHandler completed - Slack URL verification challenge handled successfully")
}

// TestSlackChallengeHandlerCustomPath tests that Slack URL verification challenges work
// when the trigger has a custom url_path (e.g. "/slack/events") instead of the default
// "/v1/webhooks/{trigger_id}" path.
func TestSlackChallengeHandlerCustomPath(t *testing.T) {
	ctx, cancel := context.WithTimeout(auth.TestContext("test-org", "test-user"), 30*time.Second)
	defer cancel()

	srv, err := server.NewCompositeServer(ctx, server.Params{
		GrpcPort: 0,
		HttpPort: 0,
		Id:       "test-slack-custom-path",
	})
	require.NoError(t, err)
	defer srv.Stop()

	// Create Slack trigger with a custom url_path
	slackConfigValues2, _ := structpb.NewStruct(map[string]interface{}{
		"signing_secret": "test-signing-secret",
	})
	slackTrigger := &triggers_pb.Trigger{
		TriggerId: "slack-custom-path",
		Name:      "Slack Custom Path Trigger",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_SLACK,
		Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
		Config: &triggers_pb.Trigger_SlackConfig{
			SlackConfig: &triggers_pb.SlackTriggerConfig{
				EventTypes: []string{"app_mention"},
				UrlPath:    "/slack/events",
			},
		},
		ConfigurationValues: slackConfigValues2,
		Workflow: &triggers_pb.Trigger_WorkflowCfgId{
			WorkflowCfgId: "dummy-workflow",
		},
	}

	service, err := NewWolveflowMemoryService(ctx, WolveflowMemoryServiceParams{
		Server:                         srv,
		AllowUnverifiedIdentityHeaders: true,
		Triggers: triggers.TriggerServiceParams{
			InitialTriggers: []*triggers_pb.Trigger{slackTrigger},
		},
	})
	require.NoError(t, err)
	defer service.Close()

	go func() {
		srv.Serve()
	}()
	time.Sleep(200 * time.Millisecond)

	httpAddr := srv.HttpAddrPort()

	// Send Slack URL verification challenge to the custom path
	challengeBody := []byte(`{"type": "url_verification", "challenge": "custom-path-token", "token": "deprecated"}`)
	challengeURL := fmt.Sprintf("http://%s/v1/hooks/test-org/slack/events", httpAddr)
	t.Logf("Sending Slack challenge to custom path: %s", challengeURL)

	challengeReq, err := http.NewRequest("POST", challengeURL, bytes.NewReader(challengeBody))
	require.NoError(t, err)
	challengeReq.Header.Set("Content-Type", "application/json")
	challengeReq.Header.Set("wolveflow-x-org-id", "test-org")
	challengeReq.Header.Set("wolveflow-x-user-id", "test-user")
	challengeReq.Header.Set("wolveflow-x-org-role", "admin")
	resp, err := http.DefaultClient.Do(challengeReq)
	require.NoError(t, err)
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	t.Logf("Challenge response status: %d, body: %s", resp.StatusCode, string(respBody))

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var challengeResp map[string]interface{}
	err = json.Unmarshal(respBody, &challengeResp)
	require.NoError(t, err)
	assert.Equal(t, "custom-path-token", challengeResp["challenge"])

	t.Log("TestSlackChallengeHandlerCustomPath completed - custom url_path works")
}

type closeRecorder struct {
	name   string
	closed *[]string
}

func (c closeRecorder) Close() error {
	*c.closed = append(*c.closed, c.name)
	return nil
}

// TestExtensionsServeRoutesUnderV1AndCloseInReverse checks the Extensions
// hook: an extension's /v1/<name> route wins over the /v1 gateway, and
// extensions are closed in reverse order.
func TestExtensionsServeRoutesUnderV1AndCloseInReverse(t *testing.T) {
	ctx, cancel := context.WithTimeout(auth.TestContext("test-org", "test-user"), 30*time.Second)
	defer cancel()

	srv, err := server.NewCompositeServer(ctx, server.Params{Id: "test-extensions"})
	require.NoError(t, err)
	defer srv.Stop()

	var closed []string
	routed := func(ctx context.Context, srv *server.Server) (io.Closer, error) {
		srv.HTTPRouter.PathPrefix("/v1/extension").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "from extension")
		})
		return closeRecorder{"routed", &closed}, nil
	}
	plain := func(ctx context.Context, srv *server.Server) (io.Closer, error) {
		return closeRecorder{"plain", &closed}, nil
	}

	service, err := NewWolveflowMemoryService(ctx, WolveflowMemoryServiceParams{
		Server:     srv,
		Extensions: []Extension{routed, plain},
	})
	require.NoError(t, err)

	go func() { _ = srv.Serve() }()
	time.Sleep(200 * time.Millisecond)

	resp, err := http.Get(fmt.Sprintf("http://%s/v1/extension/ping", srv.HttpAddrPort()))
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "from extension", string(body))

	require.NoError(t, service.Close())
	assert.Equal(t, []string{"plain", "routed"}, closed)
}

// TestExtensionErrorClosesStartedExtensions checks that a failing extension
// fails construction and closes the extensions already started.
func TestExtensionErrorClosesStartedExtensions(t *testing.T) {
	ctx, cancel := context.WithTimeout(auth.TestContext("test-org", "test-user"), 30*time.Second)
	defer cancel()

	var closed []string
	ok := func(ctx context.Context, srv *server.Server) (io.Closer, error) {
		return closeRecorder{"ok", &closed}, nil
	}
	failing := func(ctx context.Context, srv *server.Server) (io.Closer, error) {
		return nil, fmt.Errorf("boom")
	}

	srv, err := server.NewCompositeServer(ctx, server.Params{Id: "test-extension-error"})
	require.NoError(t, err)
	defer srv.Stop()

	_, err = NewWolveflowMemoryService(ctx, WolveflowMemoryServiceParams{
		Server:     srv,
		Extensions: []Extension{ok, failing},
	})
	require.ErrorContains(t, err, "boom")
	assert.Equal(t, []string{"ok"}, closed)
}
