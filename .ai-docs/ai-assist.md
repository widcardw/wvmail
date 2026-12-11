---
name: ai-assist
description: Translation and summarization privacy flow, provider selection, and the AI assist config/API
type: project
---

# AI Assist

The reading-pane toolbar has two AI actions:

- **Translate** (`ri:translate-2`) keeps the existing HTML-layout translation
  path and can use an LLM or DeepL.
- **Summarize** (`ri:sparkling-line`) sends the message text to an LLM and
  renders a Markdown summary (overview, key points, decisions, action items and
  deadlines). Summaries never use DeepL.
- **Polish** in the compose window rewrites selected draft text; it shares the
  same completion seam but is not cached.

All three can be routed through the experimental local agent (Pi) instead of a
cloud provider; see “Experimental local agent” below.

## Privacy confirmation

Before either action sends mail content off-device, `AIAssistConfirmDialog.vue`
shows:

- which provider will receive the message;
- the model when the provider is an LLM;
- a warning that the message may contain personal or confidential information;
- a **Don’t ask again** checkbox.

The dialog defaults to the provider/model saved in Settings → AI Assistance. If
DeepL is the configured translation engine and a key is present, DeepL is the
default translation choice; otherwise the configured LLM is selected.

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

Empty fields mean “use Settings → AI Assistance”. The Go service loads the
config, resolves the provider and key, and calls the shared completion seam
(`services/aiassistprovider.go`): `llmCompletion` wraps `requestLLMChat`, while
`piCompletion` runs the experimental local agent. This removes provider/key
handling from the Vue layer and keeps the dialog, direct execution and settings
page on one source of truth.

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

When `enabled` is true it takes precedence over the LLM/DeepL selection for
translation, summary and compose polish; turning it off restores the previous
cloud configuration untouched. `binary_path` is stored because a GUI launch
inherits a much shorter PATH than a terminal.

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

The settings card lives in **Settings → AI Assistance** and is intentionally
not a top-level page. The confirmation dialog shows “Pi (local agent)” instead
of the LLM list when the switch is on; the compose polish dialog hides its
provider/model row and states that Pi will be used. Pi's own credentials and
model choice are never read by wvmail; only the local binary is invoked.

## Verification

`services/aiassistservice_test.go` covers summary model selection, successful
response caching, per-model cache separation, and the confirmation preference
round-trip. `services/piassist_test.go` covers the one-shot argument list
(including every no-tools/no-session flag), stdin prompt delivery, timeout,
empty output, version probing, model-catalog parsing, `TestPi`, and a
configured Pi producing answers for translation, summary and polish. Frontend checks: `pnpm typecheck`, `pnpm lint`, `pnpm test`.
