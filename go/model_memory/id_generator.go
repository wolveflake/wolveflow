// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"context"

	"github.com/wolveflake/wolveflow/go/id"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// IdGeneratorStore implements services_pb.IdGeneratorServiceServer
type IdGeneratorStore struct {
	services_pb.UnimplementedIdGeneratorServiceServer
}

// NewIdGeneratorStore creates a new ID generator
func NewIdGeneratorStore() *IdGeneratorStore {
	return &IdGeneratorStore{}
}

func (g *IdGeneratorStore) Next(ctx context.Context, req *services_pb.NextIdRequest) (*services_pb.NextIdResponse, error) {
	return &services_pb.NextIdResponse{Id: id.Next()}, nil
}
