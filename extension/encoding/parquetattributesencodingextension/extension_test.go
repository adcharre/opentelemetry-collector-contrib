// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package parquetattributesencodingextension

import (
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/parquet-go/parquet-go"
	"github.com/parquet-go/parquet-go/format"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

var (
	traceA = pcommon.TraceID{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10}
	traceB = pcommon.TraceID{0xff, 0xee, 0xdd, 0xcc, 0xbb, 0xaa, 0x99, 0x88, 0x77, 0x66, 0x55, 0x44, 0x33, 0x22, 0x11, 0x00}
	span1  = pcommon.SpanID{0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01}
	span2  = pcommon.SpanID{0x02, 0x02, 0x02, 0x02, 0x02, 0x02, 0x02, 0x02}
	start  = time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)
)

func newTestExtension(t *testing.T, cfg *Config) *parquetAttributesExtension {
	t.Helper()
	if cfg.Compression == "" {
		cfg.Compression = CompressionZstd
	}
	require.NoError(t, cfg.Validate())
	ext, err := newExtension(cfg)
	require.NoError(t, err)
	return ext
}

func addSpan(ss ptrace.ScopeSpans, traceID pcommon.TraceID, spanID pcommon.SpanID, ts time.Time, attrs map[string]any) {
	span := ss.Spans().AppendEmpty()
	span.SetTraceID(traceID)
	span.SetSpanID(spanID)
	span.SetStartTimestamp(pcommon.NewTimestampFromTime(ts))
	span.SetEndTimestamp(pcommon.NewTimestampFromTime(ts.Add(time.Second)))
	if err := span.Attributes().FromRaw(attrs); err != nil {
		panic(err)
	}
}

func readRows(t *testing.T, data []byte) []row {
	t.Helper()
	r := parquet.NewGenericReader[row](bytes.NewReader(data))
	defer r.Close()
	rows := make([]row, r.NumRows())
	n, err := r.Read(rows)
	if err != nil {
		require.ErrorIs(t, err, io.EOF)
	}
	require.Equal(t, len(rows), n)
	return rows
}

func openFile(t *testing.T, data []byte) *parquet.File {
	t.Helper()
	f, err := parquet.OpenFile(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	return f
}

func TestMarshalTraces(t *testing.T) {
	ext := newTestExtension(t, &Config{
		SpanAttributes:     []string{"user.id", "user.email", "user.age"},
		ResourceAttributes: []string{"tenant.id"},
	})

	td := ptrace.NewTraces()
	rs := td.ResourceSpans().AppendEmpty()
	require.NoError(t, rs.Resource().Attributes().FromRaw(map[string]any{
		"tenant.id":    "acme",
		"service.name": "checkout",
	}))
	ss := rs.ScopeSpans().AppendEmpty()
	addSpan(ss, traceB, span2, start, map[string]any{
		"user.id":    "zed",
		"user.email": "zed@example.com",
		"http.route": "/not/extracted",
	})
	addSpan(ss, traceA, span1, start.Add(time.Minute), map[string]any{
		"user.id":  "alice",
		"user.age": int64(42),
	})
	// A span with no matching span attributes still gets the resource attribute rows.
	addSpan(ss, traceA, span2, start, map[string]any{"other": "x"})

	data, err := ext.MarshalTraces(td)
	require.NoError(t, err)

	tsB := start.UnixMicro()
	tsA := start.Add(time.Minute).UnixMicro()
	trA := "0102030405060708090a0b0c0d0e0f10"
	trB := "ffeeddccbbaa99887766554433221100"
	s1 := "0101010101010101"
	s2 := "0202020202020202"

	assert.Equal(t, []row{
		{TraceID: trA, SpanID: s1, Timestamp: tsA, Attribute: "tenant.id", Value: "acme"},
		{TraceID: trA, SpanID: s2, Timestamp: tsB, Attribute: "tenant.id", Value: "acme"},
		{TraceID: trB, SpanID: s2, Timestamp: tsB, Attribute: "tenant.id", Value: "acme"},
		{TraceID: trA, SpanID: s1, Timestamp: tsA, Attribute: "user.age", Value: "42"},
		{TraceID: trB, SpanID: s2, Timestamp: tsB, Attribute: "user.email", Value: "zed@example.com"},
		{TraceID: trA, SpanID: s1, Timestamp: tsA, Attribute: "user.id", Value: "alice"},
		{TraceID: trB, SpanID: s2, Timestamp: tsB, Attribute: "user.id", Value: "zed"},
	}, readRows(t, data))
}

func TestMarshalTracesSchemaAndMetadata(t *testing.T) {
	ext := newTestExtension(t, &Config{SpanAttributes: []string{"user.id"}})

	td := ptrace.NewTraces()
	ss := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty()
	addSpan(ss, traceA, span1, start, map[string]any{"user.id": "alice"})

	data, err := ext.MarshalTraces(td)
	require.NoError(t, err)
	f := openFile(t, data)

	var columns []string
	for _, field := range f.Schema().Fields() {
		columns = append(columns, field.Name())
	}
	assert.Equal(t, []string{"trace_id", "span_id", "ts", "attribute", "value"}, columns)

	ts, ok := f.Schema().Lookup("ts")
	require.True(t, ok)
	logical := ts.Node.Type().LogicalType()
	require.NotNil(t, logical)
	timestamp, ok := logical.Value.(*format.TimestampType)
	require.True(t, ok, "ts should have a timestamp logical type, got %s", logical)
	assert.IsType(t, &format.MicroSeconds{}, timestamp.Unit.Value)

	require.Len(t, f.RowGroups(), 1)
	rg := f.RowGroups()[0]

	var sorting []string
	for _, sc := range rg.SortingColumns() {
		assert.False(t, sc.Descending())
		sorting = append(sorting, sc.Path()...)
	}
	assert.Equal(t, []string{"attribute", "value", "trace_id", "span_id", "ts"}, sorting)

	valueCol, ok := f.Schema().Lookup("value")
	require.True(t, ok)
	chunk := rg.ColumnChunks()[valueCol.ColumnIndex]
	assert.NotNil(t, chunk.BloomFilter(), "value column should have a bloom filter")

	for _, col := range f.Metadata().RowGroups[0].Columns {
		assert.Equal(t, format.Zstd, col.MetaData.Codec)
	}
}

func TestMarshalTracesCompression(t *testing.T) {
	tests := []struct {
		compression Compression
		expected    format.CompressionCodec
	}{
		{CompressionNone, format.Uncompressed},
		{CompressionSnappy, format.Snappy},
		{CompressionGzip, format.Gzip},
		{CompressionZstd, format.Zstd},
	}
	for _, tt := range tests {
		t.Run(string(tt.compression), func(t *testing.T) {
			ext := newTestExtension(t, &Config{
				SpanAttributes: []string{"user.id"},
				Compression:    tt.compression,
			})
			td := ptrace.NewTraces()
			ss := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty()
			addSpan(ss, traceA, span1, start, map[string]any{"user.id": "alice"})

			data, err := ext.MarshalTraces(td)
			require.NoError(t, err)
			f := openFile(t, data)
			for _, col := range f.Metadata().RowGroups[0].Columns {
				assert.Equal(t, tt.expected, col.MetaData.Codec)
			}
			assert.Len(t, readRows(t, data), 1)
		})
	}
}

func TestMarshalTracesDeduplicates(t *testing.T) {
	ext := newTestExtension(t, &Config{
		SpanAttributes:     []string{"user.id"},
		ResourceAttributes: []string{"user.id"},
	})

	td := ptrace.NewTraces()
	rs := td.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("user.id", "alice")
	ss := rs.ScopeSpans().AppendEmpty()
	addSpan(ss, traceA, span1, start, map[string]any{"user.id": "alice"})
	addSpan(ss, traceA, span2, start, map[string]any{"user.id": "bob"})

	data, err := ext.MarshalTraces(td)
	require.NoError(t, err)

	trA := "0102030405060708090a0b0c0d0e0f10"
	ts := start.UnixMicro()
	assert.Equal(t, []row{
		{TraceID: trA, SpanID: "0101010101010101", Timestamp: ts, Attribute: "user.id", Value: "alice"},
		{TraceID: trA, SpanID: "0202020202020202", Timestamp: ts, Attribute: "user.id", Value: "alice"},
		{TraceID: trA, SpanID: "0202020202020202", Timestamp: ts, Attribute: "user.id", Value: "bob"},
	}, readRows(t, data))
}

func TestMarshalTracesValueTypes(t *testing.T) {
	ext := newTestExtension(t, &Config{
		SpanAttributes: []string{"str", "int", "double", "bool", "slice", "map", "bytes"},
	})

	td := ptrace.NewTraces()
	ss := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty()
	addSpan(ss, traceA, span1, start, map[string]any{
		"str":    "s",
		"int":    int64(7),
		"double": 1.5,
		"bool":   true,
		"slice":  []any{"a", "b"},
		"map":    map[string]any{"k": "v"},
		"bytes":  []byte{0x01, 0x02},
	})

	data, err := ext.MarshalTraces(td)
	require.NoError(t, err)

	got := map[string]string{}
	for _, r := range readRows(t, data) {
		got[r.Attribute] = r.Value
	}
	assert.Equal(t, map[string]string{
		"str":    "s",
		"int":    "7",
		"double": "1.5",
		"bool":   "true",
		"slice":  `["a","b"]`,
		"map":    `{"k":"v"}`,
		"bytes":  "AQI=",
	}, got)
}

func TestMarshalTracesNoMatches(t *testing.T) {
	ext := newTestExtension(t, &Config{SpanAttributes: []string{"user.id"}})

	for name, td := range map[string]ptrace.Traces{
		"empty": ptrace.NewTraces(),
		"no_matches": func() ptrace.Traces {
			td := ptrace.NewTraces()
			ss := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty()
			addSpan(ss, traceA, span1, start, map[string]any{"other": "x"})
			return td
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			data, err := ext.MarshalTraces(td)
			require.NoError(t, err)
			// The output is still a valid, empty parquet file.
			f := openFile(t, data)
			assert.Equal(t, int64(0), f.NumRows())
		})
	}
}

func BenchmarkMarshalTraces(b *testing.B) {
	ext, err := newExtension(&Config{
		SpanAttributes:     []string{"user.id", "user.email"},
		ResourceAttributes: []string{"tenant.id"},
		Compression:        CompressionZstd,
	})
	require.NoError(b, err)

	td := ptrace.NewTraces()
	rs := td.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("tenant.id", "acme")
	ss := rs.ScopeSpans().AppendEmpty()
	for i := range 1000 {
		traceID := traceA
		traceID[0] = byte(i)
		traceID[1] = byte(i >> 8)
		addSpan(ss, traceID, span1, start, map[string]any{
			"user.id":    "user-" + string(rune('a'+i%26)),
			"user.email": "user@example.com",
		})
	}

	b.ReportAllocs()
	for b.Loop() {
		_, err := ext.MarshalTraces(td)
		if err != nil {
			b.Fatal(err)
		}
	}
}
