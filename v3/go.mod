module github.com/newrelic/go-agent/v3

go 1.27

require (
	github.com/google/pprof v0.0.0-20260802141513-ef3492d7dac3
	github.com/nsf/jsondiff v0.0.0-20260207060731-8e8d90c4c0ac
	go.opentelemetry.io/otel/log v1.47.0
	golang.org/x/text v0.37.0
	google.golang.org/grpc v1.83.1
	google.golang.org/protobuf v1.36.11
)


retract (
	v3.44.0 // retracting release due to a typo in tagging
	v3.40.0 // this release erronously had deadlocks in utilization.go and incorrectly added aws-sdk-go to the go.mod file
	v3.34.0 // this release erronously referred to and invalid protobuf dependency
	v3.25.0 // release process error corrected in v3.25.1
	v3.22.0 // release process error corrected in v3.22.1
)
