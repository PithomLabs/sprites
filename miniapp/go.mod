module pithom.dev/slack-approvals/miniapp

go 1.27.3

require (
	github.com/PithomLabs/miniapp-studio/kernel v0.2.2
	github.com/PithomLabs/miniapp-studio/sdk v0.2.2
	github.com/PithomLabs/miniapp-studio/t1 v0.2.2
)

replace (
	github.com/PithomLabs/miniapp-studio/kernel => /home/chaschel/Documents/go/miniapp-studio-0.2.2/kernel
	github.com/PithomLabs/miniapp-studio/sdk => /home/chaschel/Documents/go/miniapp-studio-0.2.2/sdk
	github.com/PithomLabs/miniapp-studio/t1 => /home/chaschel/Documents/go/miniapp-studio-0.2.2/t1
)
