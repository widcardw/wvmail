package services

import "strings"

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
