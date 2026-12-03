// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package parquetattributesencodingextension

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/confmap/confmaptest"

	"github.com/open-telemetry/opentelemetry-collector-contrib/extension/encoding/parquetattributesencodingextension/internal/metadata"
)

func TestLoadConfig(t *testing.T) {
	cm, err := confmaptest.LoadConf(filepath.Join("testdata", "config.yaml"))
	require.NoError(t, err)

	tests := []struct {
		id          component.ID
		expected    *Config
		expectedErr string
	}{
		{
			id: component.NewIDWithName(metadata.Type, "pii"),
			expected: &Config{
				SpanAttributes:     []string{"user.id", "user.email"},
				ResourceAttributes: []string{"tenant.id"},
				Compression:        CompressionZstd,
			},
		},
		{
			id: component.NewIDWithName(metadata.Type, "snappy"),
			expected: &Config{
				SpanAttributes: []string{"user.id"},
				Compression:    CompressionSnappy,
			},
		},
		{
			id:          component.NewIDWithName(metadata.Type, "no_attributes"),
			expectedErr: "at least one of span_attributes or resource_attributes must be set",
		},
		{
			id:          component.NewIDWithName(metadata.Type, "duplicate"),
			expectedErr: `span_attributes: duplicate attribute key "user.id"`,
		},
		{
			id:          component.NewIDWithName(metadata.Type, "empty_key"),
			expectedErr: "resource_attributes: attribute key must not be empty",
		},
		{
			id:          component.NewIDWithName(metadata.Type, "bad_compression"),
			expectedErr: `unsupported compression "lzo"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.id.String(), func(t *testing.T) {
			cfg := NewFactory().CreateDefaultConfig()
			sub, err := cm.Sub(tt.id.String())
			require.NoError(t, err)
			require.NoError(t, sub.Unmarshal(cfg))

			err = confmap.Validate(cfg)
			if tt.expectedErr != "" {
				assert.ErrorContains(t, err, tt.expectedErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.expected, cfg)
		})
	}
}
