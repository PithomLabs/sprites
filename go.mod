module github.com/PithomLabs/sprites

go 1.27.3

require (
	github.com/PithomLabs/miniapp-studio v0.2.2
	github.com/PithomLabs/miniapp-studio/kernel v0.2.2
	github.com/PithomLabs/miniapp-studio/runtime v0.2.2
	github.com/PithomLabs/miniapp-studio/sdk v0.2.2
	github.com/PithomLabs/miniapp-studio/t1 v0.2.2
	github.com/PithomLabs/sprites/miniapp v0.0.0
	github.com/jackc/pgx/v5 v5.13.0
	github.com/riverqueue/river v0.51.2
	github.com/riverqueue/river/riverdriver/riverpgxv5 v0.51.2
	pithom.dev/slack-poc/miniapp v0.0.0
)

require (
	github.com/PithomLabs/miniapp v0.0.0-20261123181255-73351a801fc5 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/golang-migrate/migrate/v4 v4.20.1 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.4 // indirect
	github.com/riverqueue/river/riverdriver v0.51.2 // indirect
	github.com/riverqueue/river/rivershared v0.51.2 // indirect
	github.com/riverqueue/river/rivertype v0.51.2 // indirect
	github.com/tidwall/gjson v1.20.0 // indirect
	github.com/tidwall/match v1.2.0 // indirect
	github.com/tidwall/pretty v1.2.1 // indirect
	github.com/tidwall/sjson v1.2.5 // indirect
	go.opentelemetry.io/auto/sdk v1.2.2 // indirect
	go.opentelemetry.io/otel v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdoutlog v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdoutmetric v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdouttrace v1.48.0 // indirect
	go.opentelemetry.io/otel/log v1.48.0 // indirect
	go.opentelemetry.io/otel/log/global v1.48.0 // indirect
	go.opentelemetry.io/otel/metric v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk/log v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk/metric v1.48.0 // indirect
	go.opentelemetry.io/otel/trace v1.48.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace (
	github.com/PithomLabs/miniapp-studio => /home/chaschel/Documents/go/miniapp-studio-0.2.2
	github.com/PithomLabs/miniapp-studio/kernel => /home/chaschel/Documents/go/miniapp-studio-0.2.2/kernel
	github.com/PithomLabs/miniapp-studio/runtime => /home/chaschel/Documents/go/miniapp-studio-0.2.2/runtime
	github.com/PithomLabs/miniapp-studio/sdk => /home/chaschel/Documents/go/miniapp-studio-0.2.2/sdk
	github.com/PithomLabs/miniapp-studio/t1 => /home/chaschel/Documents/go/miniapp-studio-0.2.2/t1
	github.com/PithomLabs/sprites/miniapp => ./miniapp
	pithom.dev/slack-poc/miniapp => ../slack-poc/miniapp
)
