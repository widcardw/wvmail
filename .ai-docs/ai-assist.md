---
name: ai-assist
description: Translation and summarization privacy flow, provider selection, and the AI assist config/API
type: project
---

# AI Assist

The reading-pane toolbar has two AI actions:

- **Translate** (`ri:translate-2`) keeps the existing HTML-layout translation
  path and can use an LLM or DeepL.
- **Summarize** (`ri:sparkling-line`) sends the message text to an LLM or Pi
  and renders a Markdown summary (overview, key points, decisions, action items
  and deadlines). Summaries never use DeepL.
- **Polish** in the compose window rewrites selected draft text; it shares the
  same completion seam but is not cached.

Each action chooses its own provider and model. Providers are the configured
LLM entries, DeepL (translation only), and the experimental local agent Pi; see
“Experimental local agent” below.

## Privacy confirmation

Before any AI action sends mail content off-device, `AIAssistConfirmDialog.vue`
shows:

- which provider will receive the message;
- the model when the provider is an LLM or Pi;
- a warning that the message may contain personal or confidential information;
- a **Don’t ask again** checkbox.

The dialog defaults to the provider/model saved for the action in Settings → AI
Assistance (translation or summary), and lets the user switch provider/model for
that one action.

When the user confirms with **Don’t ask again**, the preference is persisted as
the top-level config field `skip_ai_assist_confirmation`. The same field is
controlled by the Ark UI switch on Settings → AI Assistance. Once enabled,
clicking either toolbar action starts the request immediately.

## API and configuration

`services/aiassistservice.go` owns all three operations. The frontend sends only
an `AIAssistRequest`:

```text
Text, TargetLang, Engine, LLMConfigName, LLMModel, Instruction
```

Empty fields mean “use the provider saved for this action”. The Go service
loads the config, resolves the provider and key through
`services/aiassistprovider.go`, and calls one `aiCompletion` implementation:
`llmCompletion` wraps `requestLLMChat`; `piCompletion` runs Pi. This removes
provider/key handling from the Vue layer and keeps the dialog, direct execution
and settings page on one source of truth.

The per-operation defaults live in `translation_config` as
`translation_provider`, `summary_provider` and `polish_provider`, each
`{ kind, name, model }`:

- `kind: llm` → `name` is an `LLMConfig` name, `model` one of its models;
- `kind: deepl` → translation only;
- `kind: pi` → `model` is a `provider/model` selector (empty means the
  `local_agent.model` fallback, then Pi's own default).

```yaml
translation_config:
  translation_provider: { kind: llm, name: Work, model: gpt-5 }
  summary_provider:     { kind: pi, model: deepseek/deepseek-flash }
  polish_provider:      { kind: llm, name: Work, model: gpt-5-mini }
```

The old `default_engine`, `llm_config_name`/`llm_model` and
`polish_llm_config_name`/`polish_llm_model` fields are still read when the new
selectors are absent, so existing configs keep their selection. The settings
page writes both views so an older build still sees a sensible provider.

Translation and summary results are cached for one hour. The cache key includes
the operation, text, target language, engine, and provider identity (provider +
base URL + model, or the Pi path), so switching models or Pi binaries cannot
return another provider's result. Errors are not cached. Polish is deliberately
not cached: “regenerate” must be able to produce a different answer.

The config type remains `TranslationConfig` and the YAML block remains
`translation_config`: renaming either would require a migration and would risk
silently dropping existing translation settings. The UI label is **AI
Assistance**; the route stays `/settings/translation` for the same
compatibility reason.

## Experimental local agent (Pi only)

The local-agent field is opt-in:

```yaml
translation_config:
  local_agent:
    enabled: true
    kind: pi
    binary_path: /Users/me/.local/bin/pi
    model: deepseek/deepseek-flash
```

`model` is optional: an empty value keeps Pi's own configured default. The
settings card offers `pi --list-models` selectors as datalist suggestions but
still accepts a hand-typed `provider/model` string.

`enabled` only controls whether Pi is offered as a provider. It no longer
overrides the other providers: each operation's `*_provider` selection decides
what runs. `binary_path` is stored because a GUI launch inherits a much shorter
PATH than a terminal.

`services/piassist.go` owns detection and execution:

- `DetectPi` checks the configured path, `PATH`, and common install locations
  (`~/.local/bin`, `~/.pi/agent/bin`, Homebrew prefixes).
- `ListPiModels` runs `pi --list-models` and turns its `provider model` table
  into `provider/model` selectors for the settings datalist.
- `TestPi` runs `pi --version` and one tiny `--print` prompt (no mail content)
  to distinguish “installed” from “has a usable model”; it passes the selected
  model when one is configured.
- `piCompletion` runs one shot with:
  `--print --no-session --no-tools --no-extensions --no-mcp --no-skills
  --no-context-files --no-prompt-templates --system-prompt …`.
  The prompt goes through stdin, the working directory is a fresh empty temp
  directory, and the timeout is 60 seconds.
- `--no-tools` is a security boundary, not a convenience: email text is
  untrusted and Pi's defaults include bash/edit/write. The other flags keep
  project instructions, extensions, MCP and session logs out of the answer.
The packaged app does not inherit a terminal PATH, and Pi's launcher uses
`/usr/bin/env node`. `piEnv` therefore probes Pi's managed Node, fnm/nvm,
Volta/asdf and Homebrew locations and prepends the first executable Node
directory to the child's PATH; without it a packaged build fails with
`env: node: No such file or directory` even though Pi works in a shell.

The settings card lives in **Settings → AI Assistance** and is intentionally
not a top-level page. The page has three provider/model rows (translation,
summary, polish) and the Pi card only controls Pi availability, path and the
fallback model. The confirmation and compose-polish dialogs share the same
provider/model list; selecting Pi there exposes the `pi --list-models`
selectors (with a default entry). Pi's own credentials and model choice are
never read by wvmail; only the local binary is invoked.

## Verification

`services/aiassistservice_test.go` covers summary model selection, successful
response caching, per-model cache separation, and the confirmation preference
round-trip. `services/configstore_provider_test.go` covers the legacy-field
migration and the new per-operation provider round-trip. `services/piassist_test.go` covers the one-shot argument list
(including every no-tools/no-session flag), stdin prompt delivery, timeout,
empty output, version probing, model-catalog parsing, `TestPi`, and a
configured Pi producing answers for translation, summary and polish. Frontend checks: `pnpm typecheck`, `pnpm lint`, `pnpm test`.
