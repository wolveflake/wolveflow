// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"context"

	"github.com/gorilla/mux"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/wolveflake/wolveflow/go/common/auth"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

const (
	routeIdsNext                = "/v1/id/next"
	routeEvents                 = "/v1/events"
	routeEventState             = "/v1/events/{event_id}/state"
	routeEvent                  = "/v1/events/{event_id}"
	routeEventProcess           = "/v1/event/process"
	routeWorkflowStates         = "/v1/workflow/state"
	routeWorkflowState          = "/v1/workflow/state/{workflow_id}"
	routeWorkflowConfigurations = "/v1/configs/workflow"
	routeWorkflowConfiguration  = "/v1/configs/workflow/{workflow_cfg_id}"
	routeConfigs                = "/v1/configs"
)

// registerHTTPRoutes wires the HTTP router to the generated grpc-gateway handlers.
func (s *ModelMemoryService) registerHTTPRoutes(router *mux.Router, allowUnverifiedIdentityHeaders bool) {
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if s.grpcAddr == "" {
		return
	}

	marshaler := &runtime.JSONPb{
		MarshalOptions: protojson.MarshalOptions{
			EmitUnpopulated: true,
		},
		UnmarshalOptions: protojson.UnmarshalOptions{
			DiscardUnknown: true,
		},
	}
	headerMatcher := auth.WolveflowHeaderMatcher
	if allowUnverifiedIdentityHeaders {
		headerMatcher = auth.UnverifiedIdentityHeaderMatcher
	}
	gwMux := runtime.NewServeMux(
		runtime.WithMarshalerOption(runtime.MIMEWildcard, marshaler),
		runtime.WithIncomingHeaderMatcher(headerMatcher),
	)

	dialOpts := []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}
	_ = services_pb.RegisterIdGeneratorServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)
	_ = services_pb.RegisterEventServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)
	_ = services_pb.RegisterEventProcessorHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)
	_ = services_pb.RegisterWorkflowStateServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)
	_ = services_pb.RegisterConfigurationServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)

	router.PathPrefix("/").Handler(gwMux)

	s.log.Info("Registered model memory HTTP routes (gRPC transcoding)")
}
