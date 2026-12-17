# Slack Approvals P1

Miniapp Studio API v3 POC for durable human-in-the-loop approvals driven from Slack.

Design: `miniapp.design/v1` v6, digest `2bb57f01e6e438e97da78d485d32e65c0225dc0bb12d6f40a5ae696b471b3c06`,
Sidekick artifact `art_606db28de2ac840067b9fdbb`.

P1 scope: outbound Block Kit card and durable approval (`Wait`, `TxApproval`, revision
validation, stale-revision voiding, delivery dedupe). Inbound Slack ingress is P2.
