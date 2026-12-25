// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"fmt"
	"net/url"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

const defaultWeight uint32 = 100

type Lambda struct {
	proto  *model_pb.Lambda
	URL    *url.URL
	Weight uint32
}

func newLambda(lambda *model_pb.Lambda) (*Lambda, error) {
	if lambda.GetUrl() == "" {
		return nil, fmt.Errorf("lambda url is required")
	}

	parsedURL, err := url.Parse(lambda.GetUrl())
	if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" {
		return nil, fmt.Errorf("invalid lambda url '%s': %v", lambda.GetUrl(), err)
	}

	weight := lambda.GetWeight()
	if weight == 0 {
		weight = defaultWeight
	}

	return &Lambda{
		proto:  lambda,
		URL:    parsedURL,
		Weight: weight,
	}, nil
}

// URLString returns the parsed lambda URL string.
func (l *Lambda) URLString() string {
	if l.URL == nil {
		return ""
	}
	return l.URL.String()
}

// Proto exposes the underlying protobuf for serialization needs.
func (l *Lambda) Proto() *model_pb.Lambda {
	return l.proto
}
