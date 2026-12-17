module github.com/newrelic/go-agent/v3/integrations/nranthropic

go 1.26

require (
	github.com/anthropics/anthropic-sdk-go v1.84.0
	github.com/google/uuid v1.6.0
	github.com/newrelic/go-agent/v3 v3.47.0
)


replace github.com/newrelic/go-agent/v3 => ../..
