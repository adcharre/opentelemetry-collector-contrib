// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package parquetattributesencodingextension // import "github.com/open-telemetry/opentelemetry-collector-contrib/extension/encoding/parquetattributesencodingextension"

import (
	"errors"
	"fmt"

	"github.com/parquet-go/parquet-go"
	"github.com/parquet-go/parquet-go/compress"
)

// Compression is the codec used to compress Parquet column pages.
type Compression string

const (
	CompressionNone   Compression = "none"
	CompressionSnappy Compression = "snappy"
	CompressionGzip   Compression = "gzip"
	CompressionZstd   Compression = "zstd"
)

func (c Compression) codec() (compress.Codec, error) {
	switch c {
	case CompressionNone:
		return &parquet.Uncompressed, nil
	case CompressionSnappy:
		return &parquet.Snappy, nil
	case CompressionGzip:
		return &parquet.Gzip, nil
	case CompressionZstd:
		return &parquet.Zstd, nil
	}
	return nil, fmt.Errorf("unsupported compression %q", c)
}

type Config struct {
	// SpanAttributes is the list of span attribute keys to extract.
	SpanAttributes []string `mapstructure:"span_attributes"`
	// ResourceAttributes is the list of resource attribute keys to extract.
	// A matching resource attribute produces a row for every span under that resource.
	ResourceAttributes []string `mapstructure:"resource_attributes"`
	// Compression is the codec used to compress the Parquet column pages.
	Compression Compression `mapstructure:"compression"`

	// prevent unkeyed literal initialization
	_ struct{}
}

func (c *Config) Validate() error {
	var errs []error
	if len(c.SpanAttributes) == 0 && len(c.ResourceAttributes) == 0 {
		errs = append(errs, errors.New("at least one of span_attributes or resource_attributes must be set"))
	}
	errs = append(errs, validateKeys("span_attributes", c.SpanAttributes)...)
	errs = append(errs, validateKeys("resource_attributes", c.ResourceAttributes)...)
	if _, err := c.Compression.codec(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func validateKeys(field string, keys []string) []error {
	var errs []error
	seen := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		if k == "" {
			errs = append(errs, fmt.Errorf("%s: attribute key must not be empty", field))
			continue
		}
		if _, ok := seen[k]; ok {
			errs = append(errs, fmt.Errorf("%s: duplicate attribute key %q", field, k))
		}
		seen[k] = struct{}{}
	}
	return errs
}
