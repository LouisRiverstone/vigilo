module github.com/LouisRiverstone/vigilo/perago

go 1.25.0

require (
	github.com/LouisRiverstone/perago v0.2.0
	github.com/LouisRiverstone/vigilo v0.1.0
)

require github.com/robfig/cron/v3 v3.0.1 // indirect

// Local development: the core module next door. Consumers resolve the tagged version.
replace github.com/LouisRiverstone/vigilo => ..
