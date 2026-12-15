// Copyright 2020 New Relic Corporation. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package integrationsupport exists to expose functionality to integration
// packages without adding noise to the public API.
package integrationsupport

import (
	"fmt"
	"time"

	"github.com/newrelic/go-agent/v3/internal"
	newrelic "github.com/newrelic/go-agent/v3/newrelic"
)

// nrSegment is a minimal stand-in for the segment types
// (Segment, DatastoreSegment, ExternalSegment, MessageProducerSegment).
// TODO: replace with a real shared segment interface (or concrete type) once
// the segment hook design is settled.
type nrSegment interface {
	End()
}

// AddAgentAttribute allows instrumentation packages to add agent attributes.
func AddAgentAttribute(txn *newrelic.Transaction, id string, stringVal string, otherVal interface{}) {
	if nil == txn {
		return
	}
	if aa, ok := txn.Private.(internal.AddAgentAttributer); ok {
		aa.AddAgentAttribute(id, stringVal, otherVal)
	}
}

func AddUserRootSpanAttribute(txn *newrelic.Transaction, key string, val any) error {
	if txn == nil {
		return fmt.Errorf("no transaction found")
	}
	return internal.AddUserRootSpanAttribute(txn.Private, key, val)
}

// AddAgentAttributeToSegment adds a span attribute to the span of the given
// segment, rather than to whatever span is on top of the stack.
func AddAgentAttributeToSegment(seg nrSegment, key string, val string, otherVal interface{}) {
	var st newrelic.SegmentStartTime
	switch s := seg.(type) {
	case *newrelic.DatastoreSegment:
		st = s.StartTime
	case *newrelic.ExternalSegment:
		st = s.StartTime
	case *newrelic.MessageProducerSegment:
		st = s.StartTime
	case *newrelic.Segment:
		st = s.StartTime
	default:
		return
	}
	internal.AddAgentSpanAttributeAt(st.Private, key, val, otherVal, st)
}

// AddAgentSpanAttribute allows instrumentation packages to add span attributes.
func AddAgentSpanAttribute(txn *newrelic.Transaction, key string, val string) {
	if nil == txn {
		return
	}
	internal.AddAgentSpanAttribute(txn.Private, key, val)
}

func AddSpanEventEventToTransaction(txn *newrelic.Transaction, name string, start time.Time, attrs newrelic.SpanEventAttributes) {
	if txn == nil {
		return
	}
	internal.AddSpanEventEventToTransaction(txn.Private, name, start, attrs)
}

func AddLinkToTransaction(txn *newrelic.Transaction, spanID, traceID string, start time.Time) {
	if txn == nil {
		return
	}
	internal.AddLinkToTransaction(txn.Private, spanID, traceID, start)
}

func AddLinkToSegment(seg nrSegment, spanID, traceID string, start time.Time) {
	var st newrelic.SegmentStartTime
	switch s := seg.(type) {
	case *newrelic.DatastoreSegment:
		st = s.StartTime
	case *newrelic.ExternalSegment:
		st = s.StartTime
	case *newrelic.MessageProducerSegment:
		st = s.StartTime
	case *newrelic.Segment:
		st = s.StartTime
	default:
		return
	}
	internal.AddLinkToSegment(st.Private, spanID, traceID, start, st)
}

func AddSpanEventToSegment(seg nrSegment, name string, start time.Time, attrs newrelic.SpanEventAttributes) {
	var st newrelic.SegmentStartTime
	switch s := seg.(type) {
	case *newrelic.DatastoreSegment:
		st = s.StartTime
	case *newrelic.ExternalSegment:
		st = s.StartTime
	case *newrelic.MessageProducerSegment:
		st = s.StartTime
	case *newrelic.Segment:
		st = s.StartTime
	default:
		return
	}
	internal.AddSpanEventToSegment(st.Private, name, start, attrs, st)
}

func AddOTelSpanIDToSegment(seg nrSegment, spanID string) {
	var st newrelic.SegmentStartTime
	switch s := seg.(type) {
	case *newrelic.DatastoreSegment:
		st = s.StartTime
	case *newrelic.ExternalSegment:
		st = s.StartTime
	case *newrelic.MessageProducerSegment:
		st = s.StartTime
	case *newrelic.Segment:
		st = s.StartTime
	default:
		return
	}
	internal.AddOTelSpanIDToSegment(st.Private, spanID, st)
}

// This code below is used for testing and is based on the similar code in internal_test.go in
// the newrelic package. That code is not exported, though, and we frequently need something similar
// for integration packages, so it is copied here.
const (
	testLicenseKey = "0123456789012345678901234567890123456789"
	SampleAppName  = "my app"
	TestEntityGUID = "testEntityGUID123"
)

// ExpectApp combines Application and Expect, for use in validating data in test apps
type ExpectApp struct {
	internal.Expect
	*newrelic.Application
}

// ConfigFullTraces enables distributed tracing and sets transaction
// trace and transaction trace segment thresholds to zero for full traces.
func ConfigFullTraces(cfg *newrelic.Config) {
	cfg.DistributedTracer.Enabled = true
	cfg.TransactionTracer.Segments.Threshold = 0
	cfg.TransactionTracer.Threshold.IsApdexFailing = false
	cfg.TransactionTracer.Threshold.Duration = 0
}

// NewTestApp creates an ExpectApp with the given ConnectReply function and Config function
func NewTestApp(replyfn func(*internal.ConnectReply), cfgFn ...newrelic.ConfigOption) ExpectApp {
	cfgFn = append(cfgFn,
		func(cfg *newrelic.Config) {
			// Prevent spawning app goroutines in tests.
			if !cfg.ServerlessMode.Enabled {
				cfg.Enabled = false
			}
		},
		newrelic.ConfigAppName(SampleAppName),
		newrelic.ConfigLicense(testLicenseKey),
	)

	app, err := newrelic.NewApplication(cfgFn...)
	if nil != err {
		panic(err)
	}

	internal.HarvestTesting(app.Private, replyfn)

	return ExpectApp{
		Expect:      app.Private.(internal.Expect),
		Application: app,
	}
}

// NewBasicTestApp creates an ExpectApp with the standard testing connect reply function and config
func NewBasicTestApp() ExpectApp {
	return NewTestApp(nil, BasicConfigFn)
}

// BasicConfigFn is a default config function to be used when no special settings are needed for a test app
var BasicConfigFn = func(cfg *newrelic.Config) {
	cfg.Enabled = false
}

// DTEnabledCfgFn is a reusable Config function that sets Distributed Tracing to enabled
var DTEnabledCfgFn = func(cfg *newrelic.Config) {
	cfg.Enabled = false
	cfg.DistributedTracer.Enabled = true
}

// AppLogEnabledCfgFn enables application logging features
var AppLogEnabledCfgFn = func(cfg *newrelic.Config) {
	cfg.Enabled = false
	cfg.ApplicationLogging.Enabled = true
	cfg.ApplicationLogging.Forwarding.Enabled = true
	cfg.ApplicationLogging.Metrics.Enabled = true
}

// SampleEverythingReplyFn is a reusable ConnectReply function that samples everything
var SampleEverythingReplyFn = func(reply *internal.ConnectReply) {
	reply.SetSampleEverything()
	reply.EntityGUID = TestEntityGUID
	reply.EventData = internal.DefaultEventHarvestConfig(internal.MaxTxnEvents, internal.MaxLogEvents, internal.MaxCustomEvents)
}
