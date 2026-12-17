# Client configuration

[English](client-configuration.md) | [简体中文](client-configuration.zh-CN.md)

Every client uses a member Virtual Key. The key identifies the member; model access comes from the allowlists of the Groups to which that member belongs. Clients use a logical-model code, not an upstream provider-model code.

## Endpoints

| Protocol             | Base URL                           | Supported paths                                                           | Authentication                        |
| -------------------- | ---------------------------------- | ------------------------------------------------------------------------- | ------------------------------------- |
| OpenAI compatible    | `https://<gateway-host>/v1`        | `GET /v1/models`, `POST /v1/chat/completions`, `POST /v1/responses`, `POST /v1/images/generations`, `POST /v1/embeddings` | `Authorization: Bearer <virtual-key>` |
| Anthropic compatible | `https://<gateway-host>/anthropic` | `GET /anthropic/v1/models`, `POST /anthropic/v1/messages`, `POST /anthropic/v1/messages/count_tokens` | `x-api-key: <virtual-key>` or Bearer  |

Do not send both `x-api-key` and `Authorization` to the Anthropic endpoint.

## Codex and OpenAI-compatible clients

Set the gateway base URL and Virtual Key in the shell that starts the client.

macOS/Linux:

```bash
printf 'Zentrola Virtual Key: '
read -r -s ZENTROLA_KEY
printf '\n'
export OPENAI_BASE_URL='https://<gateway-host>/v1'
export OPENAI_API_KEY="$ZENTROLA_KEY"
unset ZENTROLA_KEY
```

Windows PowerShell:

```powershell
$secureKey = Read-Host 'Zentrola Virtual Key' -AsSecureString
$zentrolaKey = [Net.NetworkCredential]::new('', $secureKey).Password
$env:OPENAI_BASE_URL = 'https://<gateway-host>/v1'
$env:OPENAI_API_KEY = $zentrolaKey
Remove-Variable secureKey, zentrolaKey
```

Select one of the logical-model codes returned by `GET /v1/models`. Client-specific configuration files and supported environment variables can change between client releases; prefer the client's current official documentation when persistent configuration is required.

For Codex personal subscriptions, `/v1/responses` is the native path. The gateway can also convert text, image, and function-tool requests from `/v1/chat/completions` to Responses and convert streaming or non-streaming results back to Chat Completions. Unsupported Chat fields return `400 INVALID_REQUEST` instead of being silently discarded. Codex subscriptions require an output limit of at least 16 tokens, so Chat `max_tokens` or `max_completion_tokens` values from 1 to 15 are raised to 16 during conversion; the actual output may exceed the client's requested limit. The subscription upstream rejects `temperature` and `top_p`: explicit default values of 1 are omitted, while other values return `400 INVALID_REQUEST`. The subscription upstream always receives a streaming request; the gateway assembles a non-streaming Chat response after upstream completion.

For Codex subscriptions on `/v1/chat/completions`, set `reasoning_effort` to select the reasoning level. The gateway maps it to `reasoning.effort`. Omit it or send `null` to use the upstream default. The gateway maps `response_format` to `text.format` for `text`, `json_object`, and `json_schema`. For `json_schema`, put `name`, `schema`, and the optional `description` and `strict` fields under `response_format.json_schema`. Available reasoning levels and output formats depend on the upstream model.

When calling `/v1/responses` through a Codex subscription, the request body must include `"stream": true`. The subscription endpoint only provides SSE, and the gateway does not re-aggregate streaming events into a non-streaming Responses JSON object; a missing or `false` `stream` returns `400 INVALID_REQUEST`. Use `/v1/chat/completions` when a non-streaming result is required.

## Claude Code and Anthropic-compatible clients

macOS/Linux:

```bash
printf 'Zentrola Virtual Key: '
read -r -s ZENTROLA_KEY
printf '\n'
export ANTHROPIC_BASE_URL='https://<gateway-host>/anthropic'
export ANTHROPIC_API_KEY="$ZENTROLA_KEY"
unset ZENTROLA_KEY
```

Windows PowerShell:

```powershell
$secureKey = Read-Host 'Zentrola Virtual Key' -AsSecureString
$zentrolaKey = [Net.NetworkCredential]::new('', $secureKey).Password
$env:ANTHROPIC_BASE_URL = 'https://<gateway-host>/anthropic'
$env:ANTHROPIC_API_KEY = $zentrolaKey
Remove-Variable secureKey, zentrolaKey
```

Configure the client to use a logical-model code returned by `GET /anthropic/v1/models`. The endpoint accepts the official Anthropic pagination parameters `limit` (1-1000), `before_id`, and `after_id`; without `limit` it returns every model. Zentrola forwards supported Messages, streaming, and tool-use traffic. `count_tokens` requires an Anthropic-compatible upstream route; Zentrola does not estimate it through an OpenAI-only upstream.

## Session and account distribution

Administrators can set route priority for each provider-model mapping on the Models page, from 1 to 100. The default is 100, and lower values are tried first; ties use ascending provider ID. A provider can have different priorities for different logical models. Zentrola orders routes by mapping priority and provider ID before protocol preference. Within the same mapping, personal subscriptions precede API keys. For Chat Completions, existing eligible routes precede Codex subscription conversion routes so enabling conversion does not redirect established traffic. When multiple accounts of the same type are available, Codex's `session-id` and Claude Code's `x-claude-code-session-id` distribute new sessions and keep later requests on the selected account. Claude Code subagents receive separate bindings through `x-claude-code-agent-id`. A binding expires after 30 days without requests.

When an account becomes unavailable, the gateway switches and updates the binding only when retrying is safe. A request with a session header and `previous_response_id` requires its original binding; Zentrola will not send that ID to another account and returns `SESSION_ROUTE_UNAVAILABLE` if the binding is missing. Ordinary requests without either session header follow the configured priority and failover behavior; requests containing `previous_response_id` do not retry on another account.

If an administrator deletes the account bound to a session, the next request selects another available account and updates the binding after a successful upstream response. If no account remains, the gateway returns a route or resource unavailable error. If the conditional update of an existing binding fails, the gateway returns 503 instead of delivering the response with stale session state.

## Direct verification

List authorized models:

```bash
curl https://<gateway-host>/v1/models \
  -H "Authorization: Bearer <virtual-key>"
```

List authorized Anthropic models:

```bash
curl https://<gateway-host>/anthropic/v1/models \
  -H "x-api-key: <virtual-key>"
```

Call Anthropic Messages:

```bash
curl https://<gateway-host>/anthropic/v1/messages \
  -H "x-api-key: <virtual-key>" \
  -H "anthropic-version: 2023-06-01" \
  -H "content-type: application/json" \
  -d '{"model":"<logical-model-code>","max_tokens":128,"messages":[{"role":"user","content":"Hello"}]}'
```

## Troubleshooting

- `401`: the Virtual Key is missing, invalid, expired, or revoked.
- `403`: the member is disabled or has not been granted the requested logical model.
- `400 INVALID_REQUEST`: the request path, headers, or body is not accepted. Common causes: calling `/v1/responses` through a Codex subscription without `"stream": true`; sending Chat fields the subscription upstream does not support; or passing non-ASCII text such as Chinese directly with `curl -d` on the Windows command line, where the body may be encoded with the local code page and is no longer valid UTF-8 JSON. Save the body as a UTF-8 file and send it with `--data-binary @body.json`.
- Route unavailable: confirm that the model, provider, mapping, and credential are enabled and that the credential is not blocked.
- `503 PROVIDER_QUOTA_EXHAUSTED`: all subscription accounts associated with this model have reached their upstream quota. Wait for the quota to reset or contact an administrator. Other account availability failures still return `RESOURCE_UNAVAILABLE`.
- Empty model list: confirm Group membership and model allowlists.
- Cross-origin Admin Web errors: update `CORS_ALLOWED_ORIGINS`; gateway API clients are not governed by browser CORS in the same way.

Use the response `X-Trace-ID`, `X-Span-ID`, or request ID to correlate a failed request with Backend logs without sharing credentials or request bodies.
