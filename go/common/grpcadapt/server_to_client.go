// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

// Package grpcadapt provides thin adapters that wrap gRPC Server interfaces
// as their Client counterparts. Each adapter simply drops the ...grpc.CallOption
// variadic parameter so that in-process Server implementations can satisfy
// Client interfaces used by state_engine.WorkflowStateParams.
package grpcadapt

import (
	"context"

	"google.golang.org/grpc"

	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// Ensure adapters satisfy their respective Client interfaces at compile time.
var (
	_ services_pb.WorkflowStateServiceClient = (*WorkflowStateClient)(nil)
	_ services_pb.EventServiceClient         = (*EventClient)(nil)
	_ services_pb.EventProcessorClient       = (*EventProcessorClient)(nil)
	_ services_pb.IdGeneratorServiceClient   = (*IdGeneratorClient)(nil)
	_ services_pb.ConfigurationServiceClient = (*ConfigurationClient)(nil)
)

// ---------- WorkflowStateClient ----------

// WorkflowStateClient adapts WorkflowStateServiceServer to WorkflowStateServiceClient.
type WorkflowStateClient struct {
	s services_pb.WorkflowStateServiceServer
}

// NewWorkflowStateClient wraps a Server as a Client.
func NewWorkflowStateClient(s services_pb.WorkflowStateServiceServer) *WorkflowStateClient {
	return &WorkflowStateClient{s: s}
}

func (a *WorkflowStateClient) GetWorkflowState(ctx context.Context, in *services_pb.GetWorkflowStateRequest, _ ...grpc.CallOption) (*services_pb.GetWorkflowStateResponse, error) {
	return a.s.GetWorkflowState(ctx, in)
}

func (a *WorkflowStateClient) ListWorkflowStates(ctx context.Context, in *services_pb.ListWorkflowStatesRequest, _ ...grpc.CallOption) (*services_pb.ListWorkflowStatesResponse, error) {
	return a.s.ListWorkflowStates(ctx, in)
}

func (a *WorkflowStateClient) SetWorkflowState(ctx context.Context, in *services_pb.SetWorkflowStateRequest, _ ...grpc.CallOption) (*services_pb.SetWorkflowStateResponse, error) {
	return a.s.SetWorkflowState(ctx, in)
}

// ---------- EventClient ----------

// EventClient adapts EventServiceServer to EventServiceClient.
type EventClient struct {
	s services_pb.EventServiceServer
}

// NewEventClient wraps a Server as a Client.
func NewEventClient(s services_pb.EventServiceServer) *EventClient {
	return &EventClient{s: s}
}

func (a *EventClient) GetEventState(ctx context.Context, in *services_pb.GetEventStateRequest, _ ...grpc.CallOption) (*services_pb.GetEventStateResponse, error) {
	return a.s.GetEventState(ctx, in)
}

func (a *EventClient) GetEvent(ctx context.Context, in *services_pb.GetEventRequest, _ ...grpc.CallOption) (*services_pb.GetEventResponse, error) {
	return a.s.GetEvent(ctx, in)
}

func (a *EventClient) StoreEvent(ctx context.Context, in *services_pb.StoreEventRequest, _ ...grpc.CallOption) (*services_pb.StoreEventResponse, error) {
	return a.s.StoreEvent(ctx, in)
}

func (a *EventClient) StoreEventState(ctx context.Context, in *services_pb.StoreEventStateRequest, _ ...grpc.CallOption) (*services_pb.StoreEventStateResponse, error) {
	return a.s.StoreEventState(ctx, in)
}

// ---------- EventProcessorClient ----------

// EventProcessorClient adapts EventProcessorServer to EventProcessorClient.
type EventProcessorClient struct {
	s services_pb.EventProcessorServer
}

// NewEventProcessorClient wraps a Server as a Client.
func NewEventProcessorClient(s services_pb.EventProcessorServer) *EventProcessorClient {
	return &EventProcessorClient{s: s}
}

func (a *EventProcessorClient) ProcessEvent(ctx context.Context, in *services_pb.ProcessEventRequest, _ ...grpc.CallOption) (*services_pb.ProcessEventResponse, error) {
	return a.s.ProcessEvent(ctx, in)
}

func (a *EventProcessorClient) ExecuteEvent(ctx context.Context, in *services_pb.ExecuteEventRequest, _ ...grpc.CallOption) (*services_pb.ExecuteEventResponse, error) {
	return a.s.ExecuteEvent(ctx, in)
}

func (a *EventProcessorClient) CancelProcessing(ctx context.Context, in *services_pb.CancelProcessingRequest, _ ...grpc.CallOption) (*services_pb.CancelProcessingResponse, error) {
	return a.s.CancelProcessing(ctx, in)
}

// ---------- IdGeneratorClient ----------

// IdGeneratorClient adapts IdGeneratorServiceServer to IdGeneratorServiceClient.
type IdGeneratorClient struct {
	s services_pb.IdGeneratorServiceServer
}

// NewIdGeneratorClient wraps a Server as a Client.
func NewIdGeneratorClient(s services_pb.IdGeneratorServiceServer) *IdGeneratorClient {
	return &IdGeneratorClient{s: s}
}

func (a *IdGeneratorClient) Next(ctx context.Context, in *services_pb.NextIdRequest, _ ...grpc.CallOption) (*services_pb.NextIdResponse, error) {
	return a.s.Next(ctx, in)
}

// ---------- ConfigurationClient ----------

// ConfigurationClient adapts ConfigurationServiceServer to ConfigurationServiceClient.
type ConfigurationClient struct {
	s services_pb.ConfigurationServiceServer
}

// NewConfigurationClient wraps a Server as a Client.
func NewConfigurationClient(s services_pb.ConfigurationServiceServer) *ConfigurationClient {
	return &ConfigurationClient{s: s}
}

func (a *ConfigurationClient) GetWorkflowConfiguration(ctx context.Context, in *services_pb.GetWorkflowConfigurationRequest, _ ...grpc.CallOption) (*services_pb.GetWorkflowConfigurationResponse, error) {
	return a.s.GetWorkflowConfiguration(ctx, in)
}

func (a *ConfigurationClient) SetWorkflowConfiguration(ctx context.Context, in *services_pb.SetWorkflowConfigurationRequest, _ ...grpc.CallOption) (*services_pb.SetWorkflowConfigurationResponse, error) {
	return a.s.SetWorkflowConfiguration(ctx, in)
}

func (a *ConfigurationClient) DeleteWorkflowConfiguration(ctx context.Context, in *services_pb.DeleteWorkflowConfigurationRequest, _ ...grpc.CallOption) (*services_pb.DeleteWorkflowConfigurationResponse, error) {
	return a.s.DeleteWorkflowConfiguration(ctx, in)
}

func (a *ConfigurationClient) GetConfig(ctx context.Context, in *services_pb.GetConfigRequest, _ ...grpc.CallOption) (*services_pb.GetConfigResponse, error) {
	return a.s.GetConfig(ctx, in)
}

func (a *ConfigurationClient) SetConfig(ctx context.Context, in *services_pb.SetConfigRequest, _ ...grpc.CallOption) (*services_pb.SetConfigResponse, error) {
	return a.s.SetConfig(ctx, in)
}

func (a *ConfigurationClient) ListProcessors(ctx context.Context, in *services_pb.ListProcessorsRequest, _ ...grpc.CallOption) (*services_pb.ListProcessorsResponse, error) {
	return a.s.ListProcessors(ctx, in)
}

func (a *ConfigurationClient) GetProcessor(ctx context.Context, in *services_pb.GetProcessorRequest, _ ...grpc.CallOption) (*services_pb.GetProcessorResponse, error) {
	return a.s.GetProcessor(ctx, in)
}

func (a *ConfigurationClient) CreateProcessor(ctx context.Context, in *services_pb.CreateProcessorRequest, _ ...grpc.CallOption) (*services_pb.CreateProcessorResponse, error) {
	return a.s.CreateProcessor(ctx, in)
}

func (a *ConfigurationClient) UpdateProcessor(ctx context.Context, in *services_pb.UpdateProcessorRequest, _ ...grpc.CallOption) (*services_pb.UpdateProcessorResponse, error) {
	return a.s.UpdateProcessor(ctx, in)
}

func (a *ConfigurationClient) DeleteProcessor(ctx context.Context, in *services_pb.DeleteProcessorRequest, _ ...grpc.CallOption) (*services_pb.DeleteProcessorResponse, error) {
	return a.s.DeleteProcessor(ctx, in)
}

func (a *ConfigurationClient) ListProcessorGrants(ctx context.Context, in *services_pb.ListProcessorGrantsRequest, _ ...grpc.CallOption) (*services_pb.ListProcessorGrantsResponse, error) {
	return a.s.ListProcessorGrants(ctx, in)
}

func (a *ConfigurationClient) PutProcessorGrant(ctx context.Context, in *services_pb.PutProcessorGrantRequest, _ ...grpc.CallOption) (*services_pb.PutProcessorGrantResponse, error) {
	return a.s.PutProcessorGrant(ctx, in)
}

func (a *ConfigurationClient) DeleteProcessorGrant(ctx context.Context, in *services_pb.DeleteProcessorGrantRequest, _ ...grpc.CallOption) (*services_pb.DeleteProcessorGrantResponse, error) {
	return a.s.DeleteProcessorGrant(ctx, in)
}

func (a *ConfigurationClient) ListGrantsForTeam(ctx context.Context, in *services_pb.ListGrantsForTeamRequest, _ ...grpc.CallOption) (*services_pb.ListGrantsForTeamResponse, error) {
	return a.s.ListGrantsForTeam(ctx, in)
}

func (a *ConfigurationClient) CreateTeam(ctx context.Context, in *services_pb.CreateTeamRequest, _ ...grpc.CallOption) (*services_pb.CreateTeamResponse, error) {
	return a.s.CreateTeam(ctx, in)
}

func (a *ConfigurationClient) GetTeam(ctx context.Context, in *services_pb.GetTeamRequest, _ ...grpc.CallOption) (*services_pb.GetTeamResponse, error) {
	return a.s.GetTeam(ctx, in)
}

func (a *ConfigurationClient) ListTeams(ctx context.Context, in *services_pb.ListTeamsRequest, _ ...grpc.CallOption) (*services_pb.ListTeamsResponse, error) {
	return a.s.ListTeams(ctx, in)
}

func (a *ConfigurationClient) DeleteTeam(ctx context.Context, in *services_pb.DeleteTeamRequest, _ ...grpc.CallOption) (*services_pb.DeleteTeamResponse, error) {
	return a.s.DeleteTeam(ctx, in)
}

func (a *ConfigurationClient) PutTeamMembership(ctx context.Context, in *services_pb.PutTeamMembershipRequest, _ ...grpc.CallOption) (*services_pb.PutTeamMembershipResponse, error) {
	return a.s.PutTeamMembership(ctx, in)
}

func (a *ConfigurationClient) DeleteTeamMembership(ctx context.Context, in *services_pb.DeleteTeamMembershipRequest, _ ...grpc.CallOption) (*services_pb.DeleteTeamMembershipResponse, error) {
	return a.s.DeleteTeamMembership(ctx, in)
}

func (a *ConfigurationClient) ListTeamMembers(ctx context.Context, in *services_pb.ListTeamMembersRequest, _ ...grpc.CallOption) (*services_pb.ListTeamMembersResponse, error) {
	return a.s.ListTeamMembers(ctx, in)
}

func (a *ConfigurationClient) SearchOrgMembers(ctx context.Context, in *services_pb.SearchOrgMembersRequest, _ ...grpc.CallOption) (*services_pb.SearchOrgMembersResponse, error) {
	return a.s.SearchOrgMembers(ctx, in)
}

func (a *ConfigurationClient) ListMyTeams(ctx context.Context, in *services_pb.ListMyTeamsRequest, _ ...grpc.CallOption) (*services_pb.ListMyTeamsResponse, error) {
	return a.s.ListMyTeams(ctx, in)
}

func (a *ConfigurationClient) ListWorkflowsByProcessor(ctx context.Context, in *services_pb.ListWorkflowsByProcessorRequest, _ ...grpc.CallOption) (*services_pb.ListWorkflowsByProcessorResponse, error) {
	return a.s.ListWorkflowsByProcessor(ctx, in)
}

func (a *ConfigurationClient) ListTeamCapabilities(ctx context.Context, in *services_pb.ListTeamCapabilitiesRequest, _ ...grpc.CallOption) (*services_pb.ListTeamCapabilitiesResponse, error) {
	return a.s.ListTeamCapabilities(ctx, in)
}

func (a *ConfigurationClient) RecordProcessorDenial(ctx context.Context, in *services_pb.RecordProcessorDenialRequest, _ ...grpc.CallOption) (*services_pb.RecordProcessorDenialResponse, error) {
	return a.s.RecordProcessorDenial(ctx, in)
}

func (a *ConfigurationClient) ListProcessorDenials(ctx context.Context, in *services_pb.ListProcessorDenialsRequest, _ ...grpc.CallOption) (*services_pb.ListProcessorDenialsResponse, error) {
	return a.s.ListProcessorDenials(ctx, in)
}

func (a *ConfigurationClient) ListGrantAudit(ctx context.Context, in *services_pb.ListGrantAuditRequest, _ ...grpc.CallOption) (*services_pb.ListGrantAuditResponse, error) {
	return a.s.ListGrantAudit(ctx, in)
}

func (a *ConfigurationClient) GetDomain(ctx context.Context, in *services_pb.GetDomainRequest, _ ...grpc.CallOption) (*services_pb.GetDomainResponse, error) {
	return a.s.GetDomain(ctx, in)
}

func (a *ConfigurationClient) ListDomains(ctx context.Context, in *services_pb.ListDomainsRequest, _ ...grpc.CallOption) (*services_pb.ListDomainsResponse, error) {
	return a.s.ListDomains(ctx, in)
}

func (a *ConfigurationClient) PutDomain(ctx context.Context, in *services_pb.PutDomainRequest, _ ...grpc.CallOption) (*services_pb.PutDomainResponse, error) {
	return a.s.PutDomain(ctx, in)
}

func (a *ConfigurationClient) DeleteDomain(ctx context.Context, in *services_pb.DeleteDomainRequest, _ ...grpc.CallOption) (*services_pb.DeleteDomainResponse, error) {
	return a.s.DeleteDomain(ctx, in)
}

func (a *ConfigurationClient) ListTriggerConfigurations(ctx context.Context, in *services_pb.ListTriggerConfigurationsRequest, _ ...grpc.CallOption) (*services_pb.ListTriggerConfigurationsResponse, error) {
	return a.s.ListTriggerConfigurations(ctx, in)
}

func (a *ConfigurationClient) ListAllTriggerConfigurations(ctx context.Context, in *services_pb.ListAllTriggerConfigurationsRequest, _ ...grpc.CallOption) (*services_pb.ListTriggerConfigurationsResponse, error) {
	return a.s.ListAllTriggerConfigurations(ctx, in)
}

func (a *ConfigurationClient) GetTriggerConfiguration(ctx context.Context, in *services_pb.GetTriggerConfigurationRequest, _ ...grpc.CallOption) (*services_pb.GetTriggerConfigurationResponse, error) {
	return a.s.GetTriggerConfiguration(ctx, in)
}

func (a *ConfigurationClient) CreateTriggerConfiguration(ctx context.Context, in *services_pb.CreateTriggerConfigurationRequest, _ ...grpc.CallOption) (*services_pb.CreateTriggerConfigurationResponse, error) {
	return a.s.CreateTriggerConfiguration(ctx, in)
}

func (a *ConfigurationClient) UpdateTriggerConfiguration(ctx context.Context, in *services_pb.UpdateTriggerConfigurationRequest, _ ...grpc.CallOption) (*services_pb.UpdateTriggerConfigurationResponse, error) {
	return a.s.UpdateTriggerConfiguration(ctx, in)
}

func (a *ConfigurationClient) DeleteTriggerConfiguration(ctx context.Context, in *services_pb.DeleteTriggerConfigurationRequest, _ ...grpc.CallOption) (*services_pb.DeleteTriggerConfigurationResponse, error) {
	return a.s.DeleteTriggerConfiguration(ctx, in)
}
