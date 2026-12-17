module pithom.dev/slack-approvals/miniapp

go 1.27.3

require (
	github.com/PithomLabs/miniapp-studio/sdk v0.2.2
	pithom.dev/slack-poc/miniapp v0.0.0
)

require (
	github.com/PithomLabs/miniapp-studio/kernel v0.2.2 // indirect
	github.com/PithomLabs/miniapp-studio/t1 v0.2.2 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/pgx/v5 v5.13.0 // indirect
	github.com/jackc/puddle/v2 v2.2.4 // indirect
	github.com/riverqueue/river v0.51.2 // indirect
	github.com/riverqueue/river/riverdriver v0.51.2 // indirect
	github.com/riverqueue/river/rivershared v0.51.2 // indirect
	github.com/riverqueue/river/rivertype v0.51.2 // indirect
	github.com/tidwall/gjson v1.20.0 // indirect
	github.com/tidwall/match v1.2.0 // indirect
	github.com/tidwall/pretty v1.2.1 // indirect
	github.com/tidwall/sjson v1.2.5 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace (
	github.com/PithomLabs/miniapp-studio/kernel => /home/chaschel/Documents/go/miniapp-studio-0.2.2/kernel
	github.com/PithomLabs/miniapp-studio/sdk => /home/chaschel/Documents/go/miniapp-studio-0.2.2/sdk
	github.com/PithomLabs/miniapp-studio/t1 => /home/chaschel/Documents/go/miniapp-studio-0.2.2/t1
	pithom.dev/slack-poc/miniapp => ../../slack-poc/miniapp
)
