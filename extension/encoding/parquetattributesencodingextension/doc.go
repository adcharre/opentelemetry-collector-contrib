// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

//go:generate make mdatagen

// Package parquetattributesencodingextension provides an encoding extension
// that marshals selected span and resource attributes into a Parquet file.
// Each output row maps a single attribute key/value pair to the trace ID,
// span ID and start timestamp of the span it was found on.
package parquetattributesencodingextension // import "github.com/open-telemetry/opentelemetry-collector-contrib/extension/encoding/parquetattributesencodingextension"
