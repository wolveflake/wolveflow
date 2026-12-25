// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package secret

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"

	common_pb "github.com/wolveflake/wolveflow/proto/common"
)

func TestResolverResolveSecret_Text(t *testing.T) {
	r := NewResolver(ResolverOptions{})
	v, err := r.ResolveSecret(context.Background(), &common_pb.SecretValue{
		Source: &common_pb.SecretValue_Text{Text: "abc"},
	})
	require.NoError(t, err)
	assert.Equal(t, "abc", v)
}

func TestResolverResolveSecret_K8sSecretRef(t *testing.T) {
	tmpDir := t.TempDir()
	secretPath := filepath.Join(tmpDir, "demo-ns", "tenant-acme-slack", "signing_secret")
	require.NoError(t, os.MkdirAll(filepath.Dir(secretPath), 0o755))
	require.NoError(t, os.WriteFile(secretPath, []byte("k8s-value\n"), 0o644))

	r := NewResolver(ResolverOptions{K8sSecretMountDir: tmpDir})
	sv := &common_pb.SecretValue{}
	err := protojson.Unmarshal([]byte(`{
		"k8sSecretRef": {
			"name": "tenant-acme-slack",
			"key": "signing_secret",
			"namespace": "demo-ns"
		}
	}`), sv)
	require.NoError(t, err)

	v, err := r.ResolveSecret(context.Background(), sv)
	require.NoError(t, err)
	assert.Equal(t, "k8s-value", v)
}

func TestResolverResolveSecret_K8sSecretRefRejectsTraversal(t *testing.T) {
	tmpDir := t.TempDir()
	// A file outside the mount root that a traversal ref would try to reach.
	outside := filepath.Join(tmpDir, "outside")
	require.NoError(t, os.MkdirAll(outside, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "passwd"), []byte("root:x:0:0"), 0o644))

	mountDir := filepath.Join(tmpDir, "mount")
	require.NoError(t, os.MkdirAll(mountDir, 0o755))

	r := NewResolver(ResolverOptions{K8sSecretMountDir: mountDir})
	sv := &common_pb.SecretValue{
		Source: &common_pb.SecretValue_K8SSecretRef{
			K8SSecretRef: &common_pb.K8SSecretRef{Name: "../outside", Key: "passwd"},
		},
	}

	_, err := r.ResolveSecret(context.Background(), sv)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "illegal path characters")
}

func TestResolverResolveSecretFromValue_StructSecret(t *testing.T) {
	r := NewResolver(ResolverOptions{})

	val := structpb.NewStructValue(&structpb.Struct{
		Fields: map[string]*structpb.Value{
			"text": structpb.NewStringValue("secret-text"),
		},
	})

	v, err := r.ResolveSecretFromValue(context.Background(), val)
	require.NoError(t, err)
	assert.Equal(t, "secret-text", v)
}

func TestResolverResolveSecret_K8sSecretRefViaAPI(t *testing.T) {
	const expectedToken = "test-token"
	const expectedNamespace = "demo-ns"
	const expectedSecretName = "tenant-acme-slack"
	const expectedSecretKey = "signing_secret"
	const expectedSecretValue = "k8s-api-value"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer "+expectedToken, r.Header.Get("Authorization"))
		assert.Equal(
			t,
			fmt.Sprintf("/api/v1/namespaces/%s/secrets/%s", expectedNamespace, expectedSecretName),
			r.URL.Path,
		)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(fmt.Sprintf(`{
			"data": {
				"%s": "%s"
			}
		}`, expectedSecretKey, base64.StdEncoding.EncodeToString([]byte(expectedSecretValue)))))
	}))
	defer server.Close()

	r := NewResolver(ResolverOptions{
		K8sAPIBaseURL:  server.URL,
		K8sBearerToken: expectedToken,
		K8sNamespace:   expectedNamespace,
		HTTPClient:     server.Client(),
	})

	sv := &common_pb.SecretValue{}
	err := protojson.Unmarshal([]byte(`{
		"k8sSecretRef": {
			"name": "tenant-acme-slack",
			"key": "signing_secret"
		}
	}`), sv)
	require.NoError(t, err)

	v, err := r.ResolveSecret(context.Background(), sv)
	require.NoError(t, err)
	assert.Equal(t, expectedSecretValue, v)
}
