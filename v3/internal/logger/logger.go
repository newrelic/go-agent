// Copyright 2020 New Relic Corporation. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package logger

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"regexp"
)

// Logger matches newrelic.Logger to allow implementations to be passed to
// internal packages.
type Logger interface {
	Error(msg string, context map[string]interface{})
	Warn(msg string, context map[string]interface{})
	Info(msg string, context map[string]interface{})
	Debug(msg string, context map[string]interface{})
	DebugEnabled() bool
}

// ShimLogger implements Logger and does nothing.
type ShimLogger struct {
	// IsDebugEnabled is useful as it allows DebugEnabled code paths to be
	// tested.
	IsDebugEnabled bool
}

// Error allows ShimLogger to implement Logger.
func (s ShimLogger) Error(string, map[string]interface{}) {}

// Warn allows ShimLogger to implement Logger.
func (s ShimLogger) Warn(string, map[string]interface{}) {}

// Info allows ShimLogger to implement Logger.
func (s ShimLogger) Info(string, map[string]interface{}) {}

// Debug allows ShimLogger to implement Logger.
func (s ShimLogger) Debug(string, map[string]interface{}) {}

// DebugEnabled allows ShimLogger to implement Logger.
func (s ShimLogger) DebugEnabled() bool { return s.IsDebugEnabled }

type logFile struct {
	l       *log.Logger
	doDebug bool
}

// New creates a basic Logger.
func New(w io.Writer, doDebug bool) Logger {
	return &logFile{
		l:       log.New(w, logPid, logFlags),
		doDebug: doDebug,
	}
}

const logFlags = log.Ldate | log.Ltime | log.Lmicroseconds

var (
	logPid = fmt.Sprintf("(%d) ", os.Getpid())

	// Alphanumerics are matched (not just hex) so region-prefixed keys such as
	// "eu01xx..." are covered. Both key=value and JSON "license_key":"value"
	// forms are handled.
	licensePrefix = `(license_key(?:\\?"\s*:\s*\\?"|=))`
	licenseKeyRe  = regexp.MustCompile(licensePrefix + `[a-zA-Z0-9.]*`)
	// licenseKeyDebugRe captures the first 10 characters of the key.
	licenseKeyDebugRe = regexp.MustCompile(licensePrefix + `([a-zA-Z0-9.]{0,10})[a-zA-Z0-9.]*`)
)

// redactLicenseKeys scrubs license keys from s. In debug mode the first 10
// characters of each key are kept; otherwise the whole key is redacted.
func redactLicenseKeys(debug bool, s string) string {
	if debug {
		return licenseKeyDebugRe.ReplaceAllString(s, "${1}${2}[redacted]")
	}
	return licenseKeyRe.ReplaceAllString(s, "${1}[redacted]")
}

func (f *logFile) fire(level, msg string, ctx map[string]interface{}) {
	js, err := json.Marshal(struct {
		Level   string                 `json:"level"`
		Event   string                 `json:"msg"`
		Context map[string]interface{} `json:"context"`
	}{
		level,
		msg,
		ctx,
	})
	if err == nil {
		// scrub license keys from any portion of the log message,
		// keeping only the first 10 characters if debug otherwise redact all
		f.l.Print(redactLicenseKeys(f.doDebug, string(js)))
	} else {
		redactedMap := make(map[string]any, len(ctx))
		for k, v := range ctx {
			if k == "payload" {
				redactedMap[k] = "[redacted]"
			} else {
				redactedMap[k] = v
			}
		}
		js, err := json.Marshal(struct {
			Level   string         `json:"level"`
			Event   string         `json:"msg"`
			Context map[string]any `json:"context"`
		}{
			level,
			msg,
			redactedMap,
		})
		if err == nil {
			f.l.Print(redactLicenseKeys(f.doDebug, string(js)))
		} else {
			f.l.Printf("unable to marshal log entry")
			// error value removed from message to avoid possibility of sensitive
			// content being leaked that way
		}
	}
}

func (f *logFile) Error(msg string, ctx map[string]interface{}) {
	f.fire("error", msg, ctx)
}
func (f *logFile) Warn(msg string, ctx map[string]interface{}) {
	f.fire("warn", msg, ctx)
}
func (f *logFile) Info(msg string, ctx map[string]interface{}) {
	f.fire("info", msg, ctx)
}
func (f *logFile) Debug(msg string, ctx map[string]interface{}) {
	if f.doDebug {
		f.fire("debug", msg, ctx)
	}
}
func (f *logFile) DebugEnabled() bool { return f.doDebug }
