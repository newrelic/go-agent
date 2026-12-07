package logger

import (
	"bytes"
	"cmp"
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

// licenseKeyRedactionCases are shared by the debug and non-debug tests. In
// expected, <K> stands for what remains of the key: the first 10 characters
// followed by "[redacted]" in debug mode, or just "[redacted]" otherwise.
type licenseKeyCase struct {
	name     string
	key      string
	msg      string
	context  map[string]interface{}
	expected []string
}

const (
	testLicenseKey = "0123456789abcdef0123456789abcdef01234567"
	testURL        = "https://collector.newrelic.com/agent_listener?license_key=" + testLicenseKey + "&method=connect"
)

var licenseKeyRedactionCases = []licenseKeyCase{
	{
		name:    "full license key",
		key:     testLicenseKey,
		context: map[string]interface{}{"url": testURL},
		expected: []string{
			"license_key=<K>",
			"method=connect",
		},
	},
	{
		name:     "short license key",
		key:      "abc123",
		context:  map[string]interface{}{"url": "license_key=abc123"},
		expected: []string{"license_key=<K>"},
	},
	{
		name: "unmarshalable payload falls back and still redacts",
		key:  testLicenseKey,
		context: map[string]interface{}{
			"url":     testURL,
			"payload": make(chan int),
		},
		expected: []string{
			"license_key=<K>",
			`"payload":"[redacted]"`,
		},
	},
	{
		name:     "key in the message",
		key:      testLicenseKey,
		msg:      "connecting with license_key=" + testLicenseKey,
		expected: []string{"connecting with license_key=<K>"},
	},
	{
		name:     "JSON form key",
		key:      testLicenseKey,
		context:  map[string]interface{}{"body": `{"license_key":"` + testLicenseKey + `"}`},
		expected: []string{`license_key\":\"<K>`},
	},
	{
		name: "multiple keys",
		key:  testLicenseKey,
		msg:  "license_key=" + testLicenseKey,
		context: map[string]interface{}{
			"a": testURL,
			"b": testURL,
		},
		expected: []string{
			`"msg":"license_key=<K>"`,
			`"a":"https://collector.newrelic.com/agent_listener?license_key=<K>\u0026`,
			`"b":"https://collector.newrelic.com/agent_listener?license_key=<K>\u0026`,
		},
	},
	{
		name:     "eu region license key",
		key:      "eu01xx66c637a29c3982469a3fe8d1982d002c4a",
		context:  map[string]interface{}{"url": "https://collector.eu01.nr-data.net/agent_listener?license_key=eu01xx66c637a29c3982469a3fe8d1982d002c4a"},
		expected: []string{"license_key=<K>"},
	},
	{
		name:     "gov region license key",
		key:      "gov01x69c637a29c3982469a3fe8d1982d002NRAL",
		context:  map[string]interface{}{"url": "https://collector.gov01.nr-data.net/agent_listener?license_key=gov01x69c637a29c3982469a3fe8d1982d002NRAL"},
		expected: []string{"license_key=<K>"},
	},
}

func runLicenseKeyRedactionCases(t *testing.T, debug bool) {
	for _, tc := range licenseKeyRedactionCases {
		t.Run(tc.name, func(t *testing.T) {
			// the part of the key that is expected to survive redaction
			kept := ""
			if debug {
				kept = tc.key[:min(10, len(tc.key))]
			}

			b := &bytes.Buffer{}
			New(b, debug).Info(cmp.Or(tc.msg, "msg"), tc.context)
			out := b.String()

			if leaked := tc.key[len(kept):]; leaked != "" && strings.Contains(out, leaked) {
				t.Errorf("license key characters %q found in log output: %s", leaked, out)
			}
			for _, e := range tc.expected {
				e = strings.ReplaceAll(e, "<K>", kept+"[redacted]")
				if !strings.Contains(out, e) {
					t.Errorf("expected %q in log output: %s", e, out)
				}
			}
		})
	}
}

func TestLicenseKeyRedactionDebug(t *testing.T) {
	runLicenseKeyRedactionCases(t, true)
}

func TestLicenseKeyRedactionWhenNotDebug(t *testing.T) {
	runLicenseKeyRedactionCases(t, false)
}
