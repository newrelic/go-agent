// Copyright 2026 New Relic Corporation. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package utilization

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/newrelic/go-agent/v3/internal/logger"
	"github.com/newrelic/go-agent/v3/internal/sysinfo"
)

const (
	ecsEC2ID     = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	ecsFargateID = "0123456789abcdef0123456789abcdef-1234567890"
	// pauseID stands in for the awsvpc pause container's ID found in
	// cgroup/mountinfo.
	pauseID = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
)

// ecsServer returns the URL of a server which always responds with the given
// status and body, and a counter of the requests it has served.
func ecsServer(t *testing.T, status int, body string) (string, *int32) {
	t.Helper()
	hits := new(int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, hits
}

func ecsBody(id string) string {
	return `{"DockerId":"` + id + `","Name":"app","Type":"NORMAL"}`
}

func TestGetECS(t *testing.T) {
	good := func(id string) func(*testing.T) string {
		return func(t *testing.T) string { url, _ := ecsServer(t, 200, ecsBody(id)); return url }
	}
	respond := func(status int, body string) func(*testing.T) string {
		return func(t *testing.T) string { url, _ := ecsServer(t, status, body); return url }
	}
	literal := func(s string) func(*testing.T) string {
		return func(*testing.T) string { return s }
	}

	testcases := []struct {
		name   string
		v4, v3 func(*testing.T) string // nil means the variable is unset
		expect string                  // empty means no ECS vendor
	}{
		{name: "v4", v4: good(ecsEC2ID), expect: ecsEC2ID},
		{name: "v3", v3: good(ecsEC2ID), expect: ecsEC2ID},
		{name: "fargate id", v4: good(ecsFargateID), expect: ecsFargateID},
		{name: "v4 preferred over v3", v4: good(ecsEC2ID), v3: good(ecsFargateID), expect: ecsEC2ID},
		{name: "v4 status error falls back to v3", v4: respond(500, ecsBody("x")), v3: good(ecsEC2ID), expect: ecsEC2ID},
		{name: "v4 bad json falls back to v3", v4: respond(200, "{"), v3: good(ecsEC2ID), expect: ecsEC2ID},
		{name: "v4 empty id falls back to v3", v4: respond(200, ecsBody("")), v3: good(ecsEC2ID), expect: ecsEC2ID},
		{name: "v4 unreachable falls back to v3", v4: literal("http://127.0.0.1:1/"), v3: good(ecsEC2ID), expect: ecsEC2ID},
		{name: "env unset"},
		{name: "env empty", v4: literal(""), v3: literal("")},
		{name: "bad url", v4: literal("://bad url"), v3: literal("://bad url")},
		{name: "unreachable", v4: literal("http://127.0.0.1:1/")},
		{name: "status error", v4: respond(500, ecsBody(ecsEC2ID))},
		{name: "bad json", v4: respond(200, "<html>")},
		{name: "empty body", v4: respond(200, "")},
		{name: "missing id", v4: respond(200, `{"Name":"app"}`)},
		{name: "empty id", v4: respond(200, ecsBody(""))},
		{name: "blank id", v4: respond(200, ecsBody("   "))},
		{name: "id of wrong type", v4: respond(200, `{"DockerId":123}`)},
		{name: "invalid id characters", v4: respond(200, ecsBody("bad$id"))},
		{name: "id too long", v4: respond(200, ecsBody(strings.Repeat("a", 256)))},
	}

	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{}
			if tc.v4 != nil {
				env["ECS_CONTAINER_METADATA_URI_V4"] = tc.v4(t)
			}
			if tc.v3 != nil {
				env["ECS_CONTAINER_METADATA_URI"] = tc.v3(t)
			}
			client := &http.Client{Timeout: providerTimeout}

			got := getECS(client, func(k string) string { return env[k] })

			if tc.expect == "" {
				if got != nil {
					t.Fatalf("expected no ECS vendor; got %+v", got)
				}
			} else if got == nil || got.DockerID != tc.expect {
				t.Fatalf("expected ecsDockerId %q; got %+v", tc.expect, got)
			}
		})
	}
}

func TestGetECSv3NotQueriedWhenV4Succeeds(t *testing.T) {
	v4, _ := ecsServer(t, 200, ecsBody(ecsEC2ID))
	v3, v3Hits := ecsServer(t, 200, ecsBody(ecsFargateID))
	env := map[string]string{
		"ECS_CONTAINER_METADATA_URI_V4": v4,
		"ECS_CONTAINER_METADATA_URI":    v3,
	}
	getECS(&http.Client{Timeout: providerTimeout}, func(k string) string { return env[k] })
	if n := atomic.LoadInt32(v3Hits); n != 0 {
		t.Errorf("v3 endpoint queried %d times after v4 succeeded", n)
	}
}

func TestECSVendorJSON(t *testing.T) {
	js, err := json.Marshal(&vendors{ECS: &ecs{DockerID: ecsFargateID}})
	if err != nil {
		t.Fatal(err)
	}
	expect := `{"ecs":{"ecsDockerId":"` + ecsFargateID + `"}}`
	if string(js) != expect {
		t.Errorf("expected: %s\n  actual: %s", expect, js)
	}
}

func TestECSAndDockerVendorJSON(t *testing.T) {
	js, err := json.Marshal(&vendors{Docker: &docker{ID: ecsEC2ID}, ECS: &ecs{DockerID: ecsEC2ID}})
	if err != nil {
		t.Fatal(err)
	}
	expect := `{"docker":{"id":"` + ecsEC2ID + `"},"ecs":{"ecsDockerId":"` + ecsEC2ID + `"}}`
	if string(js) != expect {
		t.Errorf("expected: %s\n  actual: %s", expect, js)
	}
}

func TestECSVendorSetCounts(t *testing.T) {
	v := &vendors{ECS: &ecs{DockerID: ecsEC2ID}}
	if v.isEmpty() {
		t.Error("vendors with only ECS set registers as empty")
	}
	if !v.AnySet() {
		t.Error("vendors with only ECS set does not register as set")
	}
}

// ecsOnlyTransport lets requests for host reach the real network while
// failing all others (e.g. the AWS and Azure metadata endpoints).
type ecsOnlyTransport struct{ host string }

func (rt ecsOnlyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != rt.host {
		return nil, errors.New("timed out")
	}
	return http.DefaultTransport.RoundTrip(r)
}

func TestGatherECSDockerID(t *testing.T) {
	upper := strings.ToUpper(ecsEC2ID)

	testcases := []struct {
		name string
		// DetectDocker is always on unless noDocker; DetectAWS unless noAWS.
		noDocker, noAWS bool
		// ecsStatus and ecsBody are what the ECS metadata endpoint serves;
		// an ecsStatus of 0 leaves the endpoint's environment variable unset.
		ecsStatus int
		ecsBody   string
		// fileID is the Docker ID found in cgroup/mountinfo; "" if none.
		fileID string
		// expected vendors; "" means the vendor is not sent.
		expectECS, expectDocker string
	}{
		{name: "awsvpc: pause id replaced by ECS id", ecsStatus: 200, ecsBody: ecsBody(ecsEC2ID), fileID: pauseID, expectECS: ecsEC2ID, expectDocker: ecsEC2ID},
		{name: "equal ids", ecsStatus: 200, ecsBody: ecsBody(ecsEC2ID), fileID: ecsEC2ID, expectECS: ecsEC2ID, expectDocker: ecsEC2ID},
		{name: "fargate id, docker id found is kept", ecsStatus: 200, ecsBody: ecsBody(ecsFargateID), fileID: pauseID, expectECS: ecsFargateID, expectDocker: pauseID},
		{name: "fargate id, no docker id", ecsStatus: 200, ecsBody: ecsBody(ecsFargateID), expectECS: ecsFargateID},
		{name: "uppercase ecs id is not used", ecsStatus: 200, ecsBody: ecsBody(upper), fileID: pauseID, expectECS: upper, expectDocker: pauseID},
		{name: "63 character ecs id is not used", ecsStatus: 200, ecsBody: ecsBody(ecsEC2ID[:63]), fileID: pauseID, expectECS: ecsEC2ID[:63], expectDocker: pauseID},
		{name: "65 character ecs id is not used", ecsStatus: 200, ecsBody: ecsBody(ecsEC2ID + "a"), fileID: pauseID, expectECS: ecsEC2ID + "a", expectDocker: pauseID},
		{name: "non-hex 64 character ecs id is not used", ecsStatus: 200, ecsBody: ecsBody(strings.Repeat("g", 64)), fileID: pauseID, expectECS: strings.Repeat("g", 64), expectDocker: pauseID},
		{name: "empty ecs id keeps docker id", ecsStatus: 200, ecsBody: ecsBody(""), fileID: pauseID, expectDocker: pauseID},
		{name: "ecs lookup fails keeps docker id", ecsStatus: 500, fileID: pauseID, expectDocker: pauseID},
		{name: "not ecs keeps docker id", fileID: pauseID, expectDocker: pauseID},
		{name: "no docker id: none is added", ecsStatus: 200, ecsBody: ecsBody(ecsEC2ID), expectECS: ecsEC2ID},
		{name: "DetectDocker off: no docker entry", noDocker: true, ecsStatus: 200, ecsBody: ecsBody(ecsEC2ID), fileID: pauseID, expectECS: ecsEC2ID},
		{name: "DetectAWS off: no lookup, docker id kept", noAWS: true, ecsStatus: 200, ecsBody: ecsBody(ecsEC2ID), fileID: pauseID, expectDocker: pauseID},
	}

	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var hits *int32
			var host string
			t.Setenv("ECS_CONTAINER_METADATA_URI_V4", "")
			t.Setenv("ECS_CONTAINER_METADATA_URI", "")
			if tc.ecsStatus != 0 {
				var url string
				url, hits = ecsServer(t, tc.ecsStatus, tc.ecsBody)
				host = strings.TrimPrefix(url, "http://")
				t.Setenv("ECS_CONTAINER_METADATA_URI_V4", url)
			}

			var dockerCalls int32
			origDockerID := dockerID
			dockerID = func() (string, error) {
				atomic.AddInt32(&dockerCalls, 1)
				if tc.fileID == "" {
					return "", sysinfo.ErrDockerNotFound
				}
				return tc.fileID, nil
			}
			t.Cleanup(func() { dockerID = origDockerID })

			config := Config{DetectAWS: !tc.noAWS, DetectDocker: !tc.noDocker}
			client := &http.Client{Transport: ecsOnlyTransport{host: host}}
			data := gatherWithClient(config, logger.ShimLogger{}, client)

			var gotECS, gotDocker string
			if data.Vendors != nil {
				if data.Vendors.ECS != nil {
					gotECS = data.Vendors.ECS.DockerID
				}
				if data.Vendors.Docker != nil {
					gotDocker = data.Vendors.Docker.ID
				}
			}
			if gotECS != tc.expectECS {
				t.Errorf("vendors.ecs.ecsDockerId: expected %q; got %q", tc.expectECS, gotECS)
			}
			if gotDocker != tc.expectDocker {
				t.Errorf("vendors.docker.id: expected %q; got %q", tc.expectDocker, gotDocker)
			}
			if tc.noDocker && atomic.LoadInt32(&dockerCalls) != 0 {
				t.Error("docker lookup ran with DetectDocker off")
			}
			if tc.noAWS && hits != nil && atomic.LoadInt32(hits) != 0 {
				t.Error("ECS endpoint queried with DetectAWS off")
			}
			if !tc.noAWS && hits != nil && atomic.LoadInt32(hits) == 0 {
				t.Error("ECS endpoint was not queried")
			}
		})
	}
}

func TestPreferECSDockerID(t *testing.T) {
	testcases := []struct {
		name string
		id   string
		ecs  *ecs
		want string
	}{
		{"nil ecs", pauseID, nil, pauseID},
		{"full id differs", pauseID, &ecs{DockerID: ecsEC2ID}, ecsEC2ID},
		{"full id equal", ecsEC2ID, &ecs{DockerID: ecsEC2ID}, ecsEC2ID},
		{"fargate id", pauseID, &ecs{DockerID: ecsFargateID}, pauseID},
		{"empty id", pauseID, &ecs{}, pauseID},
	}
	for _, tc := range testcases {
		if got := preferECSDockerID(tc.id, tc.ecs); got != tc.want {
			t.Errorf("%s: expected %q; got %q", tc.name, tc.want, got)
		}
	}
}
