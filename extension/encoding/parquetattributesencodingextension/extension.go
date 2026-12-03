// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package parquetattributesencodingextension // import "github.com/open-telemetry/opentelemetry-collector-contrib/extension/encoding/parquetattributesencodingextension"

import (
	"bytes"
	"cmp"
	"context"
	"encoding/hex"
	"fmt"
	"slices"

	"github.com/parquet-go/parquet-go"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"

	"github.com/open-telemetry/opentelemetry-collector-contrib/extension/encoding"
)

var _ encoding.TracesMarshalerExtension = (*parquetAttributesExtension)(nil)

// row is a single attribute key/value pair observed on a span.
type row struct {
	TraceID string `parquet:"trace_id"`
	SpanID  string `parquet:"span_id"`
	// Timestamp is the span start time in microseconds since the Unix epoch.
	// Microsecond precision is used as it is the most widely supported by query engines.
	Timestamp int64  `parquet:"ts,timestamp(microsecond)"`
	Attribute string `parquet:"attribute,dict"`
	Value     string `parquet:"value"`
}

var (
	schema = parquet.SchemaOf(new(row))

	// sortingColumns is recorded in the file metadata so readers know rows are
	// ordered by attribute then value; it must match compareRows.
	sortingColumns = []parquet.SortingColumn{
		parquet.Ascending("attribute"),
		parquet.Ascending("value"),
		parquet.Ascending("trace_id"),
		parquet.Ascending("span_id"),
		parquet.Ascending("ts"),
	}
)

func compareRows(a, b row) int {
	return cmp.Or(
		cmp.Compare(a.Attribute, b.Attribute),
		cmp.Compare(a.Value, b.Value),
		cmp.Compare(a.TraceID, b.TraceID),
		cmp.Compare(a.SpanID, b.SpanID),
		cmp.Compare(a.Timestamp, b.Timestamp),
	)
}

type parquetAttributesExtension struct {
	spanAttributes     []string
	resourceAttributes []string
	writerOptions      []parquet.WriterOption
}

func newExtension(cfg *Config) (*parquetAttributesExtension, error) {
	codec, err := cfg.Compression.codec()
	if err != nil {
		return nil, err
	}
	return &parquetAttributesExtension{
		spanAttributes:     cfg.SpanAttributes,
		resourceAttributes: cfg.ResourceAttributes,
		writerOptions: []parquet.WriterOption{
			schema,
			parquet.Compression(codec),
			parquet.SortingWriterConfig(parquet.SortingColumns(sortingColumns...)),
			// Bloom filters allow readers to skip row groups that cannot contain a looked up value.
			parquet.BloomFilters(parquet.SplitBlockFilter(10, "value")),
		},
	}, nil
}

func (e *parquetAttributesExtension) MarshalTraces(td ptrace.Traces) ([]byte, error) {
	rows := e.extractRows(td)
	slices.SortFunc(rows, compareRows)
	// Remove exact duplicates, e.g. the same key and value on both the resource and the span.
	rows = slices.CompactFunc(rows, func(a, b row) bool { return a == b })

	var buf bytes.Buffer
	w := parquet.NewGenericWriter[row](&buf, e.writerOptions...)
	if _, err := w.Write(rows); err != nil {
		return nil, fmt.Errorf("failed to write parquet rows: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("failed to close parquet writer: %w", err)
	}
	return buf.Bytes(), nil
}

func (e *parquetAttributesExtension) extractRows(td ptrace.Traces) []row {
	var rows []row
	var resourceValues []keyValue
	for _, rs := range td.ResourceSpans().All() {
		resourceValues = lookupAttributes(resourceValues[:0], rs.Resource().Attributes(), e.resourceAttributes)
		for _, ss := range rs.ScopeSpans().All() {
			for _, span := range ss.Spans().All() {
				traceID := traceIDString(span.TraceID())
				spanID := spanIDString(span.SpanID())
				ts := span.StartTimestamp().AsTime().UnixMicro()

				appendRow := func(kv keyValue) {
					rows = append(rows, row{
						Attribute: kv.key,
						Value:     kv.value,
						TraceID:   traceID,
						SpanID:    spanID,
						Timestamp: ts,
					})
				}
				for _, kv := range resourceValues {
					appendRow(kv)
				}
				attrs := span.Attributes()
				for _, key := range e.spanAttributes {
					if v, ok := attrs.Get(key); ok {
						appendRow(keyValue{key: key, value: v.AsString()})
					}
				}
			}
		}
	}
	return rows
}

type keyValue struct {
	key   string
	value string
}

func lookupAttributes(dst []keyValue, attrs pcommon.Map, keys []string) []keyValue {
	for _, key := range keys {
		if v, ok := attrs.Get(key); ok {
			dst = append(dst, keyValue{key: key, value: v.AsString()})
		}
	}
	return dst
}

func traceIDString(id pcommon.TraceID) string {
	if id.IsEmpty() {
		return ""
	}
	return hex.EncodeToString(id[:])
}

func spanIDString(id pcommon.SpanID) string {
	if id.IsEmpty() {
		return ""
	}
	return hex.EncodeToString(id[:])
}

func (*parquetAttributesExtension) Start(context.Context, component.Host) error {
	return nil
}

func (*parquetAttributesExtension) Shutdown(context.Context) error {
	return nil
}
