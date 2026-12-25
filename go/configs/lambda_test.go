// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"testing"

	"github.com/stretchr/testify/assert"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

func TestNewLambdaParsesURL(t *testing.T) {
	raw := &model_pb.Lambda{Url: "http://example.com/test"}
	lambda, err := newLambda(raw)
	assert.NoError(t, err)
	assert.Equal(t, "http://example.com/test", lambda.URLString())
	assert.Equal(t, uint32(100), lambda.Weight)
}

func TestNewLambdaInvalidURL(t *testing.T) {
	_, err := newLambda(&model_pb.Lambda{Url: "not-a-valid-url"})
	assert.Error(t, err)
}
