module pithom.dev/slack-approvals

go 1.27.3

require (
	github.com/PithomLabs/miniapp-studio v0.2.2
	github.com/PithomLabs/miniapp-studio/kernel v0.2.2
	github.com/PithomLabs/miniapp-studio/runtime v0.2.2
	github.com/PithomLabs/miniapp-studio/sdk v0.2.2
	github.com/PithomLabs/miniapp-studio/t1 v0.2.2
	github.com/jackc/pgx/v5 v5.13.0
	github.com/riverqueue/river v0.51.2
	github.com/riverqueue/river/riverdriver/riverpgxv5 v0.51.2
	pithom.dev/slack-approvals/miniapp v0.0.0
	pithom.dev/slack-poc/miniapp v0.0.0
)

replace (
	github.com/PithomLabs/miniapp-studio => /home/chaschel/Documents/go/miniapp-studio-0.2.2
	github.com/PithomLabs/miniapp-studio/kernel => /home/chaschel/Documents/go/miniapp-studio-0.2.2/kernel
	github.com/PithomLabs/miniapp-studio/runtime => /home/chaschel/Documents/go/miniapp-studio-0.2.2/runtime
	github.com/PithomLabs/miniapp-studio/sdk => /home/chaschel/Documents/go/miniapp-studio-0.2.2/sdk
	github.com/PithomLabs/miniapp-studio/t1 => /home/chaschel/Documents/go/miniapp-studio-0.2.2/t1
	pithom.dev/slack-approvals/miniapp => ./miniapp
	pithom.dev/slack-poc/miniapp => ../slack-poc/miniapp
)
