package services

import (
	"fmt"
	"strings"
)

// aiCompletion is the single text-completion seam behind every AI assist
// operation. Translation, summarisation and compose polish build their own
// prompts but must not care whether the answer comes from an HTTP provider or
// the experimental local agent.
type aiCompletion interface {
	Complete(prompt string, maxOutputTokens int) (string, error)
	Identity() string
}

// llmCompletion adapts the existing HTTP chat-completion path.
type llmCompletion struct {
	cfg LLMConfig
}

func (p llmCompletion) Complete(prompt string, maxOutputTokens int) (string, error) {
	return requestLLMChat(&p.cfg, prompt, maxOutputTokens)
}

// Identity is what the result cache keys on: switching provider, endpoint or
// model must not serve an answer produced by the previous one.
func (p llmCompletion) Identity() string {
	return strings.Join([]string{
		p.cfg.Provider,
		strings.TrimRight(p.cfg.BaseURL, "/"),
		p.cfg.Model,
	}, "|")
}

// completionForSelection resolves one provider/model choice for an operation.
// It is the only place that knows how "llm", "deepl" and "pi" differ; callers
// build prompts and never branch on the provider themselves.
func (s *AIAssistService) completionForSelection(
	cfg AppConfig,
	selection AIProviderSelection,
	allowDeepL bool,
) (aiCompletion, *LLMConfig, string, error) {
	kind := strings.ToLower(strings.TrimSpace(selection.Kind))
	if kind == "" {
		kind = "llm"
	}
	switch kind {
	case "pi":
		if !cfg.TranslationConfig.LocalAgent.Enabled {
			return nil, nil, "", fmt.Errorf("Pi is not enabled as an AI provider")
		}
		completion, err := s.localAgentCompletion(cfg, selection.Model)
		if err != nil {
			return nil, nil, "", err
		}
		return completion, nil, "pi", nil
	case "deepl":
		if !allowDeepL {
			return nil, nil, "", fmt.Errorf("DeepL can only translate; choose an LLM or Pi for this operation")
		}
		return nil, nil, "deepl", nil
	case "llm":
		resolved, err := findLLMConfig(cfg.LLMConfigs, selection.Name, selection.Model)
		if err != nil {
			return nil, nil, "", err
		}
		return llmCompletion{cfg: resolved}, &resolved, resolved.Provider, nil
	default:
		return nil, nil, "", fmt.Errorf("unsupported AI provider %q", selection.Kind)
	}
}

// requestProviderSelection lets the confirmation dialog override the saved
// default for one action. An empty selection means “use the configured default”.
func requestProviderSelection(request AIAssistRequest, fallback AIProviderSelection) AIProviderSelection {
	if strings.TrimSpace(request.Engine) == "" &&
		strings.TrimSpace(request.LLMConfigName) == "" &&
		strings.TrimSpace(request.LLMModel) == "" {
		return fallback
	}
	kind := strings.TrimSpace(request.Engine)
	if kind == "" {
		kind = "llm"
	}
	return AIProviderSelection{Kind: kind, Name: request.LLMConfigName, Model: request.LLMModel}
}
