// Copyright 2020 New Relic Corporation. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package integrationsupport

import (
	"sync"
	"testing"
	"time"

	"github.com/newrelic/go-agent/v3/internal"
	newrelic "github.com/newrelic/go-agent/v3/newrelic"
)

func TestNilTransaction(t *testing.T) {
	var txn *newrelic.Transaction

	AddAgentAttribute(txn, newrelic.AttributeHostDisplayName, "hostname", nil)
	AddAgentSpanAttribute(txn, newrelic.SpanAttributeAWSOperation, "operation")
}

func TestEmptyTransaction(t *testing.T) {
	txn := &newrelic.Transaction{}

	AddAgentAttribute(txn, newrelic.AttributeHostDisplayName, "hostname", nil)
	AddAgentSpanAttribute(txn, newrelic.SpanAttributeAWSOperation, "operation")
}

func testApp(t *testing.T) *newrelic.Application {
	app, err := newrelic.NewApplication(
		newrelic.ConfigAppName("appname"),
		newrelic.ConfigLicense("0123456789012345678901234567890123456789"),
		newrelic.ConfigEnabled(false),
		newrelic.ConfigDistributedTracerEnabled(true),
		newrelic.ConfigCodeLevelMetricsEnabled(false),
	)
	if nil != err {
		t.Fatal(err)
	}
	replyfn := func(reply *internal.ConnectReply) {
		reply.SetSampleEverything()
	}
	internal.HarvestTesting(app.Private, replyfn)
	return app
}

func TestSuccess(t *testing.T) {
	app := testApp(t)
	txn := app.StartTransaction("hello")
	AddAgentAttribute(txn, newrelic.AttributeHostDisplayName, "hostname", nil)
	segment := txn.StartSegment("mySegment")
	AddAgentSpanAttribute(txn, newrelic.SpanAttributeAWSOperation, "operation")
	segment.End()
	txn.End()

	app.Private.(internal.Expect).ExpectTxnEvents(t, []internal.WantEvent{
		{
			AgentAttributes: map[string]interface{}{
				newrelic.AttributeHostDisplayName: "hostname",
			},
		},
	})
	app.Private.(internal.Expect).ExpectSpanEvents(t, []internal.WantEvent{
		{
			Intrinsics: map[string]interface{}{
				"name":     "Custom/mySegment",
				"parentId": internal.MatchAnything,
				"category": "generic",
			},
			AgentAttributes: map[string]interface{}{
				newrelic.SpanAttributeAWSOperation: "operation",
			},
		},
		{
			Intrinsics: map[string]interface{}{
				"name":             "OtherTransaction/Go/hello",
				"transaction.name": "OtherTransaction/Go/hello",
				"category":         "generic",
				"nr.entryPoint":    true,
			},
			AgentAttributes: map[string]interface{}{
				"host.displayName": "hostname",
			},
		},
	})
}

func TestConcurrentCalls(t *testing.T) {
	// This test will fail with a data race if the txn is not properly locked
	app := testApp(t)
	txn := app.StartTransaction("hello")
	defer txn.End()
	defer txn.StartSegment("mySegment").End()

	var wg sync.WaitGroup
	addAttr := func() {
		AddAgentSpanAttribute(txn, newrelic.SpanAttributeAWSOperation, "operation")
		wg.Done()
	}

	wg.Add(1)
	go addAttr()
	wg.Wait()
}

type testSpanEventAttributes struct{}

func (testSpanEventAttributes) WriteAttributes(write func(key string, val any)) {
	write("key", "val")
}

type unsupportedSegment struct{}

func (unsupportedSegment) End() {}

// segmentCases returns one started segment of each type the hooks support.
func segmentCases(txn *newrelic.Transaction) map[string]nrSegment {
	return map[string]nrSegment{
		"Segment": &newrelic.Segment{
			StartTime: txn.StartSegmentNow(),
			Name:      "segment",
		},
		"DatastoreSegment": &newrelic.DatastoreSegment{
			StartTime:  txn.StartSegmentNow(),
			Product:    newrelic.DatastorePostgres,
			Collection: "table",
			Operation:  "SELECT",
		},
		"ExternalSegment": &newrelic.ExternalSegment{
			StartTime: txn.StartSegmentNow(),
			URL:       "http://example.com",
		},
		"MessageProducerSegment": &newrelic.MessageProducerSegment{
			StartTime:       txn.StartSegmentNow(),
			Library:         "lib",
			DestinationType: newrelic.MessageQueue,
			DestinationName: "queue",
		},
	}
}

func TestSegmentHooksReachSpan(t *testing.T) {
	for _, name := range []string{"Segment", "DatastoreSegment", "ExternalSegment", "MessageProducerSegment"} {
		name := name
		t.Run(name, func(t *testing.T) {
			app := testApp(t)
			txn := app.StartTransaction("hello")
			seg := segmentCases(txn)[name]

			now := time.Now()
			AddLinkToSegment(seg, "linkedspan", "linkedtrace", nil, now)
			AddSpanEventToSegment(seg, "eventname", now, testSpanEventAttributes{})
			AddOTelSpanIDToSegment(seg, "otelspanid")
			AddAgentAttributeToSegment(seg, newrelic.SpanAttributeStatusCode, "OK", nil)
			seg.End()
			txn.End()

			expect := app.Private.(internal.Expect)
			expect.ExpectSpanLinksAndSpanEventsPartial(t, []internal.WantEvent{{
				Intrinsics: map[string]interface{}{
					"type":          "SpanLink",
					"linkedSpanId":  "linkedspan",
					"linkedTraceId": "linkedtrace",
				},
			}}, "SpanLink")
			expect.ExpectSpanLinksAndSpanEventsPartial(t, []internal.WantEvent{{
				Intrinsics: map[string]interface{}{
					"type": "SpanEvent",
					"name": "eventname",
				},
				UserAttributes: map[string]interface{}{
					"key": "val",
				},
			}}, "SpanEvent")
		})
	}
}
