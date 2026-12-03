package logger

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestShimLogger(t *testing.T) {
	logger := ShimLogger{IsDebugEnabled: true}

	//do nothing
	m := map[string]interface{}{"key1": "val1", "key2": "val2"}
	logger.Error("Do nothing", m)
	logger.Warn("Do nothing", m)
	logger.Info("Do nothing", m)
	logger.Debug("Do nothing", m)
	enabled := logger.DebugEnabled()

	if !enabled {
		t.Error("Debug logging is not enabled")
	}
}

func TestBasicLogger(t *testing.T) {
	b := &bytes.Buffer{}
	logger := New(b, true)

	m := map[string]interface{}{"key1": "val1", "key2": "val2"}
	logger.Error("error message", m)
	logger.Warn("warn message", m)
	logger.Info("info message", m)
	logger.Debug("debug message", m)

	enabled := logger.DebugEnabled()
	if !enabled {
		t.Error("Debug logging is not enabled")
	}

	var expected []string
	expected = append(expected,
		"{\"level\":\"error\",\"msg\":\"error message\",\"context\":{\"key1\":\"val1\",\"key2\":\"val2\"}}",
		"{\"level\":\"warn\",\"msg\":\"warn message\",\"context\":{\"key1\":\"val1\",\"key2\":\"val2\"}}",
		"{\"level\":\"info\",\"msg\":\"info message\",\"context\":{\"key1\":\"val1\",\"key2\":\"val2\"}}",
		"{\"level\":\"debug\",\"msg\":\"debug message\",\"context\":{\"key1\":\"val1\",\"key2\":\"val2\"}}")

	var jsonMap map[string]interface{}
	s := strings.Split(b.String(), "\n")
	s = s[:len(s)-1]
	for i, v := range s {
		jsonStr := v[strings.Index(v, "{"):]
		err := json.Unmarshal([]byte(jsonStr), &jsonMap)
		if err != nil {
			t.Errorf("Error %v unmarshaling JSON:", err)
		}
		if jsonStr != expected[i] {
			t.Errorf("JSON string does not match expected:\n\tExpected: %v\n\tActual: %v", expected[i], jsonStr)
		}
	}
}

func TestLicenseKeyRedaction(t *testing.T) {
	const licenseKey = "0123456789abcdef0123456789abcdef01234567"
	const url = "https://collector.newrelic.com/agent_listener?license_key=" + licenseKey + "&method=connect"

	testcases := []struct {
		name     string
		context  map[string]interface{}
		expected []string
	}{
		{
			name:    "full license key keeps first 10 characters",
			context: map[string]interface{}{"url": url},
			expected: []string{
				"license_key=0123456789[redacted]",
				"method=connect",
			},
		},
		{
			name:     "short license key is fully kept and marked redacted",
			context:  map[string]interface{}{"url": "license_key=abc123"},
			expected: []string{"license_key=abc123[redacted]"},
		},
		{
			name: "unmarshalable payload falls back and still redacts",
			context: map[string]interface{}{
				"url":     url,
				"payload": make(chan int),
			},
			expected: []string{
				"license_key=0123456789[redacted]",
				`"payload":"[redacted]"`,
			},
		},
	}

	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			b := &bytes.Buffer{}
			New(b, false).Info("msg", tc.context)
			out := b.String()

			if strings.Contains(out, licenseKey) {
				t.Errorf("full license key found in log output: %s", out)
			}
			if strings.Contains(out, licenseKey[10:]) {
				t.Errorf("license key characters past the first 10 found in log output: %s", out)
			}
			for _, e := range tc.expected {
				if !strings.Contains(out, e) {
					t.Errorf("expected %q in log output: %s", e, out)
				}
			}
		})
	}
}

func TestRegionLicenseKeyRedaction(t *testing.T) {
	keys := []string{
		"eu01xx66c637a29c3982469a3fe8d1982d002c4a",
		"gov01x69c637a29c3982469a3fe8d1982d002NRAL",
	}
	for _, key := range keys {
		t.Run(key[:6], func(t *testing.T) {
			b := &bytes.Buffer{}
			New(b, false).Info("msg", map[string]interface{}{
				"url": "https://collector.eu01.nr-data.net/agent_listener?license_key=" + key + "&method=connect",
			})
			out := b.String()

			if strings.Contains(out, key[10:]) {
				t.Errorf("license key characters past the first 10 found in log output: %s", out)
			}
			if want := "license_key=" + key[:10] + "[redacted]"; !strings.Contains(out, want) {
				t.Errorf("expected %q in log output: %s", want, out)
			}
		})
	}
}
