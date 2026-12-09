// Package nranthropic provides New Relic instrumentation for the Anthropic Go
// SDK (github.com/anthropics/anthropic-sdk-go).
//
// Wrap your Anthropic client with NewClient, then use nrClient.Messages.New in
// place of client.Messages.New to automatically record LlmChatCompletionSummary
// and LlmChatCompletionMessage custom events and a segment under the active
// transaction — mirroring the Python agent's mlmodel_anthropic instrumentation.
//
// The New Relic transaction must be present in the context (via
// newrelic.NewContext) for instrumentation to activate. AI monitoring must also
// be enabled on the application (newrelic.ConfigAIMonitoringEnabled(true)).
package nranthropic

import (
	"context"
	"fmt"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/packages/ssestream"
	"github.com/google/uuid"
	"github.com/newrelic/go-agent/v3/internal"
	"github.com/newrelic/go-agent/v3/newrelic"
	"github.com/newrelic/go-agent/v3/newrelic/integrationsupport"
)

// Version is the current version of the nranthropic integration.
const Version = "0.1.0"

var reportStreamingDisabled func()

func init() {
	reportStreamingDisabled = sync.OnceFunc(func() {
		internal.TrackUsage("Go", "ML", "Streaming", "Disabled")
	})
	info, ok := debug.ReadBuildInfo()
	if info != nil && ok {
		for _, module := range info.Deps {
			if module != nil && strings.Contains(module.Path, "anthropic-sdk-go") {
				internal.TrackUsage("Go", "ML", "Anthropic", module.Version)
				return
			}
		}
	}
	internal.TrackUsage("Go", "ML", "Anthropic", "unknown")
}

// NRClient wraps an Anthropic client with New Relic instrumentation.
type NRClient struct {
	Client   anthropic.Client
	Messages NRMessageService
}

// NRMessageService wraps the Anthropic MessageService with instrumentation.
type NRMessageService struct {
	messages         *anthropic.MessageService
	app              *newrelic.Application
	customAttributes map[string]any
}

// NewClient creates an NRClient wrapping a new Anthropic client initialized with opts.
func NewClient(app *newrelic.Application, opts ...option.RequestOption) *NRClient {
	nrc := &NRClient{Client: anthropic.NewClient(opts...)}
	nrc.Messages = NRMessageService{
		messages:         &nrc.Client.Messages,
		app:              app,
		customAttributes: make(map[string]any),
	}
	return nrc
}

// AddCustomAttributes attaches llm.* prefixed key-value pairs to all LLM events
// recorded by this client.
func (c *NRClient) AddCustomAttributes(attrs map[string]any) {
	for k, v := range attrs {
		if strings.HasPrefix(k, "llm.") {
			c.Messages.customAttributes[k] = v
		}
	}
}

// New wraps client.Messages.New with New Relic instrumentation.
//
// If ctx carries a New Relic transaction (via newrelic.NewContext) that
// transaction is used and its lifecycle is left to the caller. If no
// transaction is present a new one named "AnthropicMessageNew" is started and
// ended automatically. AI monitoring must be enabled on the application
// (newrelic.ConfigAIMonitoringEnabled(true)); otherwise the call is forwarded
// to the underlying SDK without instrumentation.
func (s *NRMessageService) New(ctx context.Context, params anthropic.MessageNewParams, opts ...option.RequestOption) (*anthropic.Message, error) {
	cfg, _ := s.app.Config()
	collectData, _ := cfg.AIMDataCollection()
	if !collectData {
		return s.messages.New(ctx, params, opts...)
	}

	txn := newrelic.FromContext(ctx)
	if txn == nil {
		txn = s.app.StartTransaction("AnthropicMessageNew")
		defer txn.End()
		ctx = newrelic.NewContext(ctx, txn)
	}

	integrationsupport.AddAgentAttribute(txn, "llm", "", true)

	completionID := uuid.New().String()
	spanID := txn.GetTraceMetadata().SpanID
	traceID := txn.GetTraceMetadata().TraceID

	seg := txn.StartSegment("Llm/completion/Anthropic/New")
	start := time.Now()
	resp, err := s.messages.New(ctx, params, opts...)
	duration := time.Since(start).Milliseconds()
	seg.End()

	if err != nil {
		txn.NoticeError(newrelic.Error{
			Message: err.Error(),
			Class:   "AnthropicError",
			Attributes: map[string]any{
				"completion_id": completionID,
			},
		})
		s.recordSummary(completionID, spanID, traceID, params, nil, duration, true)
		s.recordMessages(completionID, spanID, traceID, params, nil)
		return resp, err
	}

	s.recordSummary(completionID, spanID, traceID, params, resp, duration, false)
	s.recordMessages(completionID, spanID, traceID, params, resp)
	return resp, nil
}

func (s *NRMessageService) recordSummary(completionID, spanID, traceID string, params anthropic.MessageNewParams, resp *anthropic.Message, duration int64, isError bool) {
	data := map[string]any{
		"id":                 completionID,
		"span_id":            spanID,
		"trace_id":           traceID,
		"request.model":      string(params.Model),
		"request.max_tokens": params.MaxTokens,
		"vendor":             "anthropic",
		"ingest_source":      "Go",
		"duration":           duration,
	}

	if params.Temperature.Valid() {
		data["request.temperature"] = params.Temperature.Value
	}

	if isError {
		data["error"] = true
		data["response.number_of_messages"] = len(params.Messages)
	} else if resp != nil {
		data["response.model"] = string(resp.Model)
		data["response.choices.finish_reason"] = string(resp.StopReason)
		data["response.number_of_messages"] = len(params.Messages) + 1
		data["response.cache_creation_input_tokens"] = resp.Usage.CacheCreationInputTokens
		data["response.cache_read_input_tokens"] = resp.Usage.CacheReadInputTokens
		data["response.prompt_tokens"] = resp.Usage.InputTokens
		data["response.completion_tokens"] = resp.Usage.OutputTokens
		data["response.total_tokens"] = resp.Usage.InputTokens + resp.Usage.OutputTokens
	}

	s.appendCustomAttrs(data)
	s.app.RecordCustomEvent("LlmChatCompletionSummary", data)
}

func (s *NRMessageService) recordMessages(completionID, spanID, traceID string, params anthropic.MessageNewParams, resp *anthropic.Message) {
	cfg, _ := s.app.Config()
	_, recordContent := cfg.AIMDataCollection()
	model := string(params.Model)
	if resp != nil {
		model = string(resp.Model)
	}

	for i, msg := range params.Messages {
		text := extractParamText(msg.Content)
		data := map[string]any{
			"id":             uuid.New().String(),
			"span_id":        spanID,
			"trace_id":       traceID,
			"role":           string(msg.Role),
			"completion_id":  completionID,
			"sequence":       i,
			"response.model": model,
			"vendor":         "anthropic",
			"ingest_source":  "Go",
		}
		if recordContent && text != "" {
			data["content"] = text
		}
		if tokens, ok := s.app.InvokeLLMTokenCountCallback(model, text); ok {
			data["token_count"] = tokens
		}
		s.appendCustomAttrs(data)
		s.app.RecordCustomEvent("LlmChatCompletionMessage", data)
	}

	if resp == nil {
		return
	}

	responseText := extractResponseText(resp.Content)
	responseSeq := len(params.Messages)
	data := map[string]any{
		"id":             fmt.Sprintf("%s-%d", resp.ID, responseSeq),
		"span_id":        spanID,
		"trace_id":       traceID,
		"role":           "assistant",
		"completion_id":  completionID,
		"sequence":       responseSeq,
		"response.model": model,
		"vendor":         "anthropic",
		"ingest_source":  "Go",
		"is_response":    true,
	}
	if recordContent && responseText != "" {
		data["content"] = responseText
	}
	if tokens, ok := s.app.InvokeLLMTokenCountCallback(model, responseText); ok {
		data["token_count"] = tokens
	}
	s.appendCustomAttrs(data)
	s.app.RecordCustomEvent("LlmChatCompletionMessage", data)
}

func (s *NRMessageService) appendCustomAttrs(data map[string]any) {
	for k, v := range s.customAttributes {
		data[k] = v
	}
}

func extractParamText(blocks []anthropic.ContentBlockParamUnion) string {
	var parts []string
	for _, b := range blocks {
		if b.OfText != nil {
			parts = append(parts, b.OfText.Text)
		}
	}
	return strings.Join(parts, " ")
}

func extractResponseText(blocks []anthropic.ContentBlockUnion) string {
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, " ")
}

// NRMessageStreamWrapper wraps an Anthropic SSE stream with New Relic instrumentation.
// Call Next() to advance the stream, Current() to read the current event, Err() to
// check for errors, and Close() to flush NR events and release resources.
type NRMessageStreamWrapper struct {
	stream           *ssestream.Stream[anthropic.MessageStreamEventUnion]
	app              *newrelic.Application
	txn              *newrelic.Transaction
	txnOwned         bool
	seg              *newrelic.Segment
	customAttributes map[string]any
	params           anthropic.MessageNewParams
	completionID     string
	spanID           string
	traceID          string
	responseText     strings.Builder
	responseID       string
	responseModel    string
	stopReason       string
	start            time.Time
}

// NewStreaming wraps client.Messages.NewStreaming with New Relic instrumentation.
// The returned wrapper exposes Next/Current/Err/Close matching the underlying
// ssestream.Stream API. Call Close() after the stream is consumed to record NR events.
func (s *NRMessageService) NewStreaming(ctx context.Context, params anthropic.MessageNewParams, opts ...option.RequestOption) *NRMessageStreamWrapper {
	cfg, _ := s.app.Config()

	if !cfg.AIMonitoring.Streaming.Enabled {
		if reportStreamingDisabled != nil {
			reportStreamingDisabled()
		}
	}

	collectData, _ := cfg.AIMDataCollection()
	if !collectData || !cfg.AIMonitoring.Streaming.Enabled {
		return &NRMessageStreamWrapper{
			app:    s.app,
			params: params,
			stream: s.messages.NewStreaming(ctx, params, opts...),
			start:  time.Now(),
		}
	}

	txn := newrelic.FromContext(ctx)
	txnOwned := false
	if txn == nil {
		txn = s.app.StartTransaction("AnthropicMessageNewStreaming")
		txnOwned = true
		ctx = newrelic.NewContext(ctx, txn)
	}

	integrationsupport.AddAgentAttribute(txn, "llm", "", true)
	seg := txn.StartSegment("Llm/completion/Anthropic/NewStreaming")

	return &NRMessageStreamWrapper{
		app:              s.app,
		txn:              txn,
		txnOwned:         txnOwned,
		seg:              seg,
		customAttributes: s.customAttributes,
		params:           params,
		completionID:     uuid.New().String(),
		spanID:           txn.GetTraceMetadata().SpanID,
		traceID:          txn.GetTraceMetadata().TraceID,
		start:            time.Now(),
		stream:           s.messages.NewStreaming(ctx, params, opts...),
	}
}

// Next advances the stream to the next event and accumulates response state.
func (w *NRMessageStreamWrapper) Next() bool {
	if !w.stream.Next() {
		return false
	}
	event := w.stream.Current()
	switch v := event.AsAny().(type) {
	case anthropic.MessageStartEvent:
		w.responseID = v.Message.ID
		w.responseModel = string(v.Message.Model)
	case anthropic.ContentBlockDeltaEvent:
		if delta, ok := v.Delta.AsAny().(anthropic.TextDelta); ok {
			w.responseText.WriteString(delta.Text)
		}
	case anthropic.MessageDeltaEvent:
		w.stopReason = string(v.Delta.StopReason)
	}
	return true
}

// Current returns the most recent stream event.
func (w *NRMessageStreamWrapper) Current() anthropic.MessageStreamEventUnion {
	return w.stream.Current()
}

// Err returns any error encountered during streaming.
func (w *NRMessageStreamWrapper) Err() error {
	return w.stream.Err()
}

// Close records LlmChatCompletionSummary and LlmChatCompletionMessage events,
// ends the segment, ends the transaction if it was started by this wrapper,
// and closes the underlying stream.
func (w *NRMessageStreamWrapper) Close() error {
	w.recordCustomEvent()
	if w.txnOwned {
		w.txn.End()
	}
	return w.stream.Close()
}

func (w *NRMessageStreamWrapper) recordCustomEvent() {
	cfg, _ := w.app.Config()
	collectData, recordContent := cfg.AIMDataCollection()
	if !collectData || !cfg.AIMonitoring.Streaming.Enabled {
		return
	}

	if w.seg != nil {
		w.seg.End()
	}

	duration := time.Since(w.start).Milliseconds()
	isError := w.stream.Err() != nil

	if isError {
		w.txn.NoticeError(newrelic.Error{
			Message: w.stream.Err().Error(),
			Class:   "AnthropicError",
			Attributes: map[string]any{
				"completion_id": w.completionID,
			},
		})
	}

	model := string(w.params.Model)
	if w.responseModel != "" {
		model = w.responseModel
	}

	summaryData := map[string]any{
		"id":                 w.completionID,
		"span_id":            w.spanID,
		"trace_id":           w.traceID,
		"request.model":      string(w.params.Model),
		"request.max_tokens": w.params.MaxTokens,
		"vendor":             "anthropic",
		"ingest_source":      "Go",
		"duration":           duration,
	}
	if w.params.Temperature.Valid() {
		summaryData["request.temperature"] = w.params.Temperature.Value
	}
	if isError {
		summaryData["error"] = true
		summaryData["response.number_of_messages"] = len(w.params.Messages)
	} else {
		summaryData["response.model"] = model
		if w.stopReason != "" {
			summaryData["response.choices.finish_reason"] = w.stopReason
		}
		summaryData["response.number_of_messages"] = len(w.params.Messages) + 1
	}
	w.appendCustomAttrs(summaryData)
	w.app.RecordCustomEvent("LlmChatCompletionSummary", summaryData)

	for i, msg := range w.params.Messages {
		text := extractParamText(msg.Content)
		msgData := map[string]any{
			"id":             uuid.New().String(),
			"span_id":        w.spanID,
			"trace_id":       w.traceID,
			"role":           string(msg.Role),
			"completion_id":  w.completionID,
			"sequence":       i,
			"response.model": model,
			"vendor":         "anthropic",
			"ingest_source":  "Go",
		}
		if recordContent && text != "" {
			msgData["content"] = text
		}
		if tokens, ok := w.app.InvokeLLMTokenCountCallback(model, text); ok {
			msgData["token_count"] = tokens
		}
		w.appendCustomAttrs(msgData)
		w.app.RecordCustomEvent("LlmChatCompletionMessage", msgData)
	}

	if isError {
		return
	}

	responseText := w.responseText.String()
	responseSeq := len(w.params.Messages)
	respData := map[string]any{
		"id":             fmt.Sprintf("%s-%d", w.responseID, responseSeq),
		"span_id":        w.spanID,
		"trace_id":       w.traceID,
		"role":           "assistant",
		"completion_id":  w.completionID,
		"sequence":       responseSeq,
		"response.model": model,
		"vendor":         "anthropic",
		"ingest_source":  "Go",
		"is_response":    true,
	}
	if recordContent && responseText != "" {
		respData["content"] = responseText
	}
	if tokens, ok := w.app.InvokeLLMTokenCountCallback(model, responseText); ok {
		respData["token_count"] = tokens
	}
	w.appendCustomAttrs(respData)
	w.app.RecordCustomEvent("LlmChatCompletionMessage", respData)
}

func (w *NRMessageStreamWrapper) appendCustomAttrs(data map[string]any) {
	for k, v := range w.customAttributes {
		data[k] = v
	}
}
