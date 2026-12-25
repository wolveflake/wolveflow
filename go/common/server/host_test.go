// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompositeServerHostBindsAndAdvertisesHost(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	srv, err := NewCompositeServer(ctx, Params{Id: "test", Host: "127.0.0.1"})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = srv.grpcListener.Close()
		_ = srv.httpListener.Close()
	})

	for name, addr := range map[string]string{
		"grpc listener":   srv.grpcListener.Addr().String(),
		"http listener":   srv.httpListener.Addr().String(),
		"advertised grpc": srv.Addr(),
		"advertised http": srv.HttpAddrPort(),
	} {
		h, _, err := net.SplitHostPort(addr)
		require.NoError(t, err, name)
		assert.Equal(t, "127.0.0.1", h, name)
	}
}
