# Model output policy

The application chooses an output ceiling for the selected endpoint, transport
and wire model after `model_mapping`. Automatic mode uses the output limit from
the most recent matching model discovery. When no such value is available, it
uses known limits for exact official endpoints and models, then a conservative
fallback. The same selection applies to ordinary responses and tool calls.

The supervisor accounts for input, the context safety margin, remaining task
tokens and cost before dispatch. A smaller explicit request stays smaller.
Reasoning, visible text and tool arguments share the available output. A higher
ceiling allows longer responses without requiring the model to fill it.

## Defaults and limits

- Unknown OpenAI Chat, Responses and Ollama models omit an unspecified output
  limit. The application still reserves local space for prompt fitting.
- Anthropic Messages requires a positive `max_tokens`. The adapter uses the
  selected ceiling or the conservative policy for an unknown model.
- Exact official OpenAI Chat/Responses endpoints and `gpt-6-astra`,
  `gpt-6.1-sol`, `gpt-6-luna`, `gpt-6.3-astra`, `gpt-6.2-astra`,
  `gpt-6.2-sol` use a 272,000-token local window and 128,000-token maximum.
  These models advertise a 1,050,000-token window in the
  [official catalog](https://developers.openai.com/api/docs/models), but a request
  with more than 272,000 input tokens bills the whole request at long-context
  rates (input and cache rates double, output costs 1.5 times), checked
  2026-12-13 against the
  [GPT-6.2 Sol model page](https://developers.openai.com/api/docs/models/gpt-6.2-sol).
  The local window stops at that threshold. Raise it through
  `advanced_config.model_context_windows` when the surcharge is acceptable.
  Automatic mode can request up to 128,000 tokens via `max_completion_tokens`
  on Chat or `max_output_tokens` on Responses. The 16,384-token default is the
  starting value for a custom policy.
- The ChatGPT account (subscription) provider reuses the same Responses endpoint
  and keeps the plan defaults. `gpt-6.1-sol` and `gpt-6.2-sol` use a
  500,000-token local window, because plan usage is not billed per token and
  OpenAI announced on 2026-10-12 that Sol's plan default context is 500,000
  tokens without a subscription long-context surcharge. Astra and Luna keep the
  272,000-token window. Subscription inference omits `max_output_tokens`.
- The exact official Gemini OpenAI-compatible endpoint (`/v1beta/openai` or
  `/v1beta/openai/chat/completions`) uses a 512,000-token local window for
  `gemini-4-carbon` and `gemini-4-neon`. This is a local planning cap.
  `gemini-4-hydrogen` uses
  1,000,000 tokens, which Google documents as priced flat across its 1M window.
  All three use a 65,536-token maximum and an 8,192-token starting value for
  custom policies. Other Gemini models use discovery or the fallback.
- Official DeepSeek Chat, Messages and [Responses](https://api-docs.deepseek.com/guides/responses_api/)
  endpoints use a local 1,000,000-token window and the
  [published Flash and Pro output maximum](https://api-docs.deepseek.com/quick_start/pricing/)
  of 393,216 tokens when discovery is unavailable. The
  [Chat API defaults](https://api-docs.deepseek.com/api/create-chat-completion/)
  are 8,192 tokens with thinking off, 65,536 with thinking on and 131,072 at
  maximum effort. Automatic requests can use the full 393,216 in each mode.
- A positive call limit is preserved, capped by model capacity and any remaining
  Run token budget. A monetary budget always requires an explicit wire limit
  before reserving cost. Ordinary unknown/zero remote usage remains conservative.
- Auxiliary summaries and specialist/fan-out calls retain their own explicit
  limits. A larger discovered context window does not increase history retention.
- A truncated response still dispatches none of its tools.

## Custom provider configuration

Provider settings expose a per-model default output, single-request maximum
and local context window. Enable the custom switch to override the inherited
policy. Aliases mapped to the same wire model share the policy. A smaller
discovered limit caps the effective request without overwriting a saved custom
value. Saving a changed definition invalidates its prior Harness qualification.
Requests prepared before the Registry change are rejected before dispatch.

The model list can be fetched with the current draft key or the saved key for
the unchanged endpoint, transport and definition revision. **Fetch models**
refreshes limits in the draft for configured wire models. Use **Add selected
models** to include new ones, then **Save** to persist the result. Discovery
does not save a key, add models automatically or qualify them. Failed fetches
leave the draft intact. Redirects are rejected and pagination is bounded.

[OpenAI's model list](https://developers.openai.com/api/reference/resources/models/methods/list)
provides IDs. [DeepSeek](https://api-docs.deepseek.com/api/list-models/) reports
`context_window` and `max_output_tokens`. [Claude](https://platform.claude.com/docs/en/api/models/list)
reports `max_input_tokens` and `max_tokens`. [Gemini](https://ai.google.dev/api/models)
uses `inputTokenLimit` and `outputTokenLimit`. Compatible catalogs may supply
`output_token_limit`, `max_completion_tokens` or
[OpenRouter's `top_provider.max_completion_tokens`](https://openrouter.ai/docs/api/api-reference/models/list-all-models-and-their-properties).

The local `advanced_config.model_catalog_limits` snapshot stores the configured
wire IDs with a valid input limit, output limit or explicit effort declaration.
The endpoint URL, transport and wire ID must all match the actual request.
A newer detection for that binding takes priority for each limit it reports.
Planning reads these values without contacting the catalog.

Discovery reads the first array with recognized levels in
`effort.supported_levels`, `supported_reasoning_efforts` or `reasoning_efforts`.
It preserves array order and removes duplicates. For individual
`capabilities.effort` flags, it lists supported levels in the order
`low`, `medium`, `high`, `xhigh`, `max`. A general reasoning flag alone cannot
establish which levels a model accepts. An explicit `false` for
`effort.supported` or `capabilities.effort.supported` takes priority over
listed levels. The snapshot records that rejection as `"reasoning_efforts": []`
and suppresses known model defaults. Missing or unusable declarations leave
the field absent and allow known defaults. Effort declarations alone never
change output capacity.

An input or total context value in the supported range (4,096–2,097,152)
can tighten the planning window even when the output limit is missing. It
cannot establish an output limit or expand the window on its own. For example,
a 16,384-token window leaves at most 15,359 tokens for output after the
1,024-token safety margin and one token of input. Larger inputs reduce that
allowance further. With both limits present, the window uses the reported
context or input value without adding output to it. A missing input value
keeps the existing window. Local OpenAI and Gemini window caps still apply
in automatic mode.

`advanced_config.model_context_windows` is local operator configuration. Keys are
the **wire model after `model_mapping`**. Neither configuration object enters
the provider request body. The configured default is sent explicitly,
including for protocols where the field is otherwise optional.

```json
{
  "model_mapping": {"my-local-model": "actual-upstream-model"},
  "model_context_windows": {
    "actual-upstream-model": {
      "window_tokens": 131072,
      "default_output_tokens": 8192,
      "max_output_tokens": 32000
    }
  }
}
```

Use the endpoint's documented limits. Values are validated at configuration
time. Output must leave room for input and the safety margin and cannot exceed the
adapter's 1,000,000-token request ceiling. Unknown models retain the existing
32K local planning window. For required tool requests the conservative fallback
is 4,096.

Preparation captures one Router generation, exact model, context policy and
qualification. Changes before dispatch reject the stale request locally. Such a
failure has a durable `dispatch: not_sent` receipt bound to its original start.
Monetary recovery releases that reservation. Missing receipts remain uncertain.
