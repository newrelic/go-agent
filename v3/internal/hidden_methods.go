// Copyright 2020 New Relic Corporation. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package internal

import (
	"fmt"
	"io"
	"time"
)

// This file contains interfaces that are implemented by Transaction and
// Application but not exposed as public methods so they will only be used in
// integration packages.

// ServerlessWriter is implemented by newrelic.Application.
type ServerlessWriter interface {
	ServerlessWrite(arn string, writer io.Writer)
}

// ServerlessWrite exists to avoid type assertion in the nrlambda integration
// package.
func ServerlessWrite(app interface{}, arn string, writer io.Writer) {
	if s, ok := app.(ServerlessWriter); ok {
		s.ServerlessWrite(arn, writer)
	}
}

// AddAgentAttributer allows instrumentation to add agent attributes without
// exposing a Transaction method.
type AddAgentAttributer interface {
	AddAgentAttribute(name string, stringVal string, otherVal interface{})
}

// AddAgentSpanAttributer should be implemented by the Transaction.
type AddAgentSpanAttributer interface {
	AddAgentSpanAttribute(key string, val string)
}

type AddUserRootSpanAttributer interface {
	AddUserRootSpanAttribute(key string, val any) error
}

// AddAgentSpanAtAttributer should be implemented by the thread held in
// SegmentStartTime.Private. startTime is a newrelic.SegmentStartTime; it is
// typed any because this package cannot import newrelic (import cycle).
type AddAgentSpanAtAttributer interface {
	AddAgentSpanAttributeAt(key, val string, otherVal interface{}, startTime any)
}

type AddLinkToTransactioner interface {
	AddLinkToTransaction(spanID, traceID string, start time.Time)
}

type AddLinkToSegmenter interface {
	AddLinkToSegment(spanID, traceID string, start time.Time, startTime any)
}

type AddSpanEventToSegmenter interface {
	AddSpanEventToSegment(name string, start time.Time, attrs any, startTime any)
}

type AddOTelSpanIDToSegmenter interface {
	AddOTelSpanIDToSegment(otelSpanID string, startTime any)
}

type AddSpanEventEventToTransactioner interface {
	AddSpanEventEventToTransaction(name string, start time.Time, attrs any)
}

// AddAgentSpanAttribute allows instrumentation packages to add span attributes.
func AddAgentSpanAttribute(txn interface{}, key string, val string) {
	if aa, ok := txn.(AddAgentSpanAttributer); ok {
		aa.AddAgentSpanAttribute(key, val)
	}
}

func AddUserRootSpanAttribute(txn any, key string, val any) error {
	if aa, ok := txn.(AddUserRootSpanAttributer); ok {
		return aa.AddUserRootSpanAttribute(key, val)
	}
	return fmt.Errorf("unable to deterimne underlying transaction")
}

// AddAgentSpanAttributeAt adds a span attribute to the span identified by
// startTime rather than the top of the stack.
func AddAgentSpanAttributeAt(seg interface{}, key string, val string, otherVal interface{}, startTime any) {
	if aa, ok := seg.(AddAgentSpanAtAttributer); ok {
		aa.AddAgentSpanAttributeAt(key, val, otherVal, startTime)
	}

}

func AddSpanEventEventToTransaction(txn interface{}, name string, start time.Time, attrs any) {
	if aa, ok := txn.(AddSpanEventEventToTransactioner); ok {
		aa.AddSpanEventEventToTransaction(name, start, attrs)
	}
}

func AddLinkToTransaction(txn interface{}, spanID, traceID string, start time.Time) {
	if aa, ok := txn.(AddLinkToTransactioner); ok {
		aa.AddLinkToTransaction(spanID, traceID, start)
	}
}

// AddLinkToSegment adds a span link to the span identified by startTime (a
// newrelic.SegmentStartTime, typed any to avoid an import cycle). thd is
// SegmentStartTime.Private.
func AddLinkToSegment(thd interface{}, spanID, traceID string, start time.Time, startTime any) {
	if aa, ok := thd.(AddLinkToSegmenter); ok {
		aa.AddLinkToSegment(spanID, traceID, start, startTime)
	}
}

func AddSpanEventToSegment(thd interface{}, name string, start time.Time, attrs any, startTime any) {
	if aa, ok := thd.(AddSpanEventToSegmenter); ok {
		aa.AddSpanEventToSegment(name, start, attrs, startTime)
	}
}

func AddOTelSpanIDToSegment(thd interface{}, otelSpanID string, startTime any) {
	if aa, ok := thd.(AddOTelSpanIDToSegmenter); ok {
		aa.AddOTelSpanIDToSegment(otelSpanID, startTime)
	}
}
