module github.com/newrelic/go-agent/v3/integrations/nrzerolog

go 1.26

require (
	github.com/newrelic/go-agent/v3 v3.47.0
	github.com/rs/zerolog v1.28.0
)

replace github.com/newrelic/go-agent/v3 => ../..
