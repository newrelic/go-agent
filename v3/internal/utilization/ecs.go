// Copyright 2026 New Relic Corporation. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package utilization

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
)

// ECS container metadata endpoint environment variables, in order of
// preference.
var ecsMetadataEnvVars = []string{
	"ECS_CONTAINER_METADATA_URI_V4",
	"ECS_CONTAINER_METADATA_URI",
}

// A full Docker container ID: 64 lowercase hex characters. Fargate IDs
// (<32 hex>-<digits>) are not.
var fullDockerIDRegex = regexp.MustCompile(`^[0-9a-f]{64}$`)

type ecs struct {
	DockerID string `json:"ecsDockerId,omitempty"`
}

func gatherECS(util *Data, client *http.Client) error {
	if e := getECS(client, os.Getenv); e != nil {
		util.Vendors.ECS = e
	}
	return nil
}

// getECS returns the ID of this container as reported by the ECS container
// metadata endpoint, or nil if it is unavailable for any reason. No errors are
// returned so that customers who aren't running ECS are never warned.
func getECS(client *http.Client, getenv func(key string) string) *ecs {
	for _, name := range ecsMetadataEnvVars {
		if url := getenv(name); url != "" {
			if id := getECSDockerID(client, url); id != "" {
				return &ecs{DockerID: id}
			}
		}
	}
	return nil
}

func getECSDockerID(client *http.Client, url string) string {
	response, err := client.Get(url)
	if err != nil {
		return ""
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return ""
	}

	var metadata struct {
		DockerID string `json:"DockerId"`
	}
	if err := json.NewDecoder(response.Body).Decode(&metadata); err != nil {
		return ""
	}

	id, err := normalizeValue(metadata.DockerID)
	if err != nil {
		return ""
	}
	return id
}

// preferECSDockerID returns the ECS DockerId when it is a full Docker container
// ID, otherwise the ID found in cgroup/mountinfo. On EC2 awsvpc the latter is
// the ID of the hidden pause container rather than of this container.
func preferECSDockerID(id string, e *ecs) string {
	if e != nil && fullDockerIDRegex.MatchString(e.DockerID) {
		return e.DockerID
	}
	return id
}
