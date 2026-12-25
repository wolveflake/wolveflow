// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package event_processor_memory

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

func TestBranchRoutesValue(t *testing.T) {
	routes := branchRoutesValue([]configs.BranchTarget{
		{TargetStepID: 2, Branch: &model_pb.Branch{Name: "faq", Description: "answer it"}},
		{TargetStepID: 3, Branch: &model_pb.Branch{Name: "continue"}},
	})

	require.Equal(t, []interface{}{
		map[string]interface{}{"name": "faq", "description": "answer it"},
		map[string]interface{}{"name": "continue", "description": ""},
	}, routes.AsInterface())
}

func TestResolveSelectedBranch(t *testing.T) {
	routes := []configs.BranchTarget{
		{TargetStepID: 2, Branch: &model_pb.Branch{Name: "faq"}},
		{TargetStepID: 3, Branch: &model_pb.Branch{Name: "continue"}},
	}
	control, err := structpb.NewStruct(map[string]interface{}{"branch": "FAQ"})
	require.NoError(t, err)
	id, err := resolveSelectedBranch(control, routes)
	require.NoError(t, err)
	require.Equal(t, uint32(2), id)

	control, err = structpb.NewStruct(map[string]interface{}{"branch": "unknown"})
	require.NoError(t, err)
	_, err = resolveSelectedBranch(control, routes)
	require.ErrorContains(t, err, "is not configured")

	control, err = structpb.NewStruct(map[string]interface{}{})
	require.NoError(t, err)
	_, err = resolveSelectedBranch(control, routes)
	require.ErrorContains(t, err, "must select a branch")

	control, err = structpb.NewStruct(map[string]interface{}{"branch": "faq"})
	require.NoError(t, err)
	id, err = resolveSelectedBranch(control, nil)
	require.ErrorContains(t, err, "is not configured")
	require.Zero(t, id)

	id, err = resolveSelectedBranch(nil, nil)
	require.NoError(t, err)
	require.Zero(t, id)

	_, err = resolveSelectedBranch(nil, routes)
	require.ErrorContains(t, err, "must select a branch")
}
