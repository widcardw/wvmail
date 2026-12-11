package services

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// AIAssistRequest is the frontend's complete input for one translation,
// summary or compose-text polish. API keys and provider configuration stay on
// the Go side; empty fields mean "use the selection saved in Settings → AI 辅助".
type AIAssistRequest struct {
	Text          string
	TargetLang    string
	Engine        string
	LLMConfigName string
	LLMModel      string
	// Instruction is an optional user request for PolishText (tone, length,
	// formality, etc.). It is sent with the source text and never cached.
	Instruction string
}

// AIAssistService provides translation and summarisation for the message being
// read. It resolves the selected provider from config on every call, so the
// confirmation dialog, a skipped confirmation and the settings page all share
// one source of truth.
type AIAssistService struct {
	cfg   *ConfigService
	cache sync.Map // map[string]cachedAIResult
}

type cachedAIResult struct {
	text      string
	timestamp time.Time
}

func NewAIAssistService(cfg *ConfigService) *AIAssistService {
	return &AIAssistService{cfg: cfg}
}

// TranslateText translates text using the configured LLM, DeepL account or the
// experimental local agent. The local agent, when enabled, takes precedence so
// one switch covers translation, summary and polish.
func (s *AIAssistService) TranslateText(request AIAssistRequest) (string, error) {
	if strings.TrimSpace(request.Text) == "" {
		return "", fmt.Errorf("no email content to translate")
	}
	cfg, err := s.loadConfig()
	if err != nil {
		return "", err
	}

	targetLang := firstNonEmpty(
		request.TargetLang,
		cfg.TranslationConfig.DefaultTargetLang,
		"zh-CN",
	)
	engine := strings.ToLower(firstNonEmpty(
		request.Engine,
		cfg.TranslationConfig.DefaultEngine,
		"llm",
	))

	var llmCfg *LLMConfig
	var completion aiCompletion
	provider := engine
	if cfg.TranslationConfig.LocalAgent.Enabled {
		completion, err = s.localAgentCompletion(cfg)
		if err != nil {
			return "", err
		}
		provider = "pi"
		engine = "pi"
	} else {
		switch engine {
		case "llm":
			resolved, err := resolveAIAssistLLM(
				cfg,
				request.LLMConfigName,
				request.LLMModel,
			)
			if err != nil {
				return "", err
			}
			llmCfg = &resolved
			completion = llmCompletion{cfg: resolved}
			provider = resolved.Provider
		case "deepl":
			// DeepL has no model selection.
		default:
			return "", fmt.Errorf("unsupported translation engine: %q", engine)
		}
	}

	key := s.cacheKey("translate", request.Text, targetLang, engine, completionIdentity(completion, provider))
	if cached, ok := s.getFromCache(key); ok {
		return cached, nil
	}

	var result string
	if engine == "deepl" {
		result, err = s.translateDeepL(request.Text, targetLang, cfg.TranslationConfig.DeepLAuthKey)
	} else {
		result, err = completion.Complete(translatePrompt(request.Text, targetLang), maxOutputFor(llmCfg))
	}
	if err != nil {
		return "", err
	}
	s.storeInCache(key, result)
	return result, nil
}

// SummarizeText turns the message into a concise overview, key points and
// action items. It uses the local agent when enabled, otherwise an LLM.
func (s *AIAssistService) SummarizeText(request AIAssistRequest) (string, error) {
	if strings.TrimSpace(request.Text) == "" {
		return "", fmt.Errorf("no email content to summarize")
	}
	cfg, err := s.loadConfig()
	if err != nil {
		return "", err
	}
	targetLang := firstNonEmpty(
		request.TargetLang,
		cfg.TranslationConfig.DefaultTargetLang,
		"zh-CN",
	)

	var llmCfg *LLMConfig
	var completion aiCompletion
	provider := "llm"
	if cfg.TranslationConfig.LocalAgent.Enabled {
		completion, err = s.localAgentCompletion(cfg)
		if err != nil {
			return "", err
		}
		provider = "pi"
	} else {
		resolved, err := resolveAIAssistLLM(cfg, request.LLMConfigName, request.LLMModel)
		if err != nil {
			return "", err
		}
		llmCfg = &resolved
		completion = llmCompletion{cfg: resolved}
		provider = resolved.Provider
	}

	key := s.cacheKey("summary", request.Text, targetLang, provider, completionIdentity(completion, provider))
	if cached, ok := s.getFromCache(key); ok {
		return cached, nil
	}
	result, err := completion.Complete(summaryPrompt(request.Text, targetLang), maxOutputFor(llmCfg))
	if err != nil {
		return "", err
	}
	s.storeInCache(key, result)
	return result, nil
}

// PolishText rewrites selected compose text. It returns only the polished plain
// text (no explanation) so the frontend can replace the selection verbatim.
// Results are not cached: "regenerate" should be able to produce a different
// answer, and the user can edit the source/instruction between calls.
func (s *AIAssistService) PolishText(request AIAssistRequest) (string, error) {
	if strings.TrimSpace(request.Text) == "" {
		return "", fmt.Errorf("no text selected to polish")
	}
	cfg, err := s.loadConfig()
	if err != nil {
		return "", err
	}

	var llmCfg *LLMConfig
	var completion aiCompletion
	if cfg.TranslationConfig.LocalAgent.Enabled {
		completion, err = s.localAgentCompletion(cfg)
		if err != nil {
			return "", err
		}
	} else {
		resolved, err := resolvePolishLLM(cfg, request.LLMConfigName, request.LLMModel)
		if err != nil {
			return "", err
		}
		llmCfg = &resolved
		completion = llmCompletion{cfg: resolved}
	}

	result, err := completion.Complete(polishPrompt(request.Text, request.Instruction), maxOutputFor(llmCfg))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(result), nil
}

func maxOutputFor(cfg *LLMConfig) int {
	if cfg != nil && cfg.MaxOutputTokens > 0 {
		return cfg.MaxOutputTokens
	}
	return defaultMaxOutputTokens
}

func completionIdentity(completion aiCompletion, fallback string) string {
	if completion == nil {
		return fallback
	}
	return completion.Identity()
}

func (s *AIAssistService) loadConfig() (AppConfig, error) {
	if s.cfg == nil {
		return AppConfig{}, fmt.Errorf("AI assist config service is not available")
	}
	return s.cfg.GetConfig()
}

func resolveAIAssistLLM(cfg AppConfig, name, model string) (LLMConfig, error) {
	if strings.TrimSpace(name) == "" && strings.TrimSpace(model) == "" {
		name = cfg.TranslationConfig.LLMConfigName
		model = cfg.TranslationConfig.LLMModel
	}
	return findLLMConfig(cfg.LLMConfigs, name, model)
}

func resolvePolishLLM(cfg AppConfig, name, model string) (LLMConfig, error) {
	if strings.TrimSpace(name) == "" && strings.TrimSpace(model) == "" {
		name = cfg.TranslationConfig.PolishLLMConfigName
		model = cfg.TranslationConfig.PolishLLMModel
	}
	if strings.TrimSpace(name) == "" && strings.TrimSpace(model) == "" {
		name = cfg.TranslationConfig.LLMConfigName
		model = cfg.TranslationConfig.LLMModel
	}
	return findLLMConfig(cfg.LLMConfigs, name, model)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func (s *AIAssistService) cacheKey(
	operation, text, targetLang, engine, identity string,
) string {
	h := sha256.Sum256([]byte(strings.Join(
		[]string{operation, text, targetLang, engine, identity},
		"\x00",
	)))
	return fmt.Sprintf("%x", h[:16])
}

func (s *AIAssistService) getFromCache(key string) (string, bool) {
	if value, ok := s.cache.Load(key); ok {
		entry := value.(cachedAIResult)
		if time.Since(entry.timestamp) < time.Hour {
			return entry.text, true
		}
		s.cache.Delete(key)
	}
	return "", false
}

func (s *AIAssistService) storeInCache(key, text string) {
	s.cache.Store(key, cachedAIResult{text: text, timestamp: time.Now()})
}

func translatePrompt(text, targetLang string) string {
	return fmt.Sprintf(
		"Translate the following text to %s. Preserve any email formatting, line breaks, and "+
			"only respond with the translation, no explanations.\n\n%s",
		targetLang, text,
	)
}

func summaryPrompt(text, targetLang string) string {
	return fmt.Sprintf(
		"Summarize the email below for a busy reader.\n"+
			"- Write the summary in %s.\n"+
			"- Start with a one-sentence overview, then list the key points, decisions, "+
			"action items, and deadlines.\n"+
			"- Preserve names, dates, amounts, and commitments exactly.\n"+
			"- Do not invent facts. If something is unclear, say so.\n"+
			"- Use concise Markdown. Do not repeat the whole email or add a preamble.\n\n"+
			"Email:\n<email>\n%s\n</email>",
		targetLang, text,
	)
}

func polishPrompt(text, instruction string) string {
	base := "Polish the email text below for sending.\n" +
		"- Keep the original meaning, facts, names, dates, amounts, commitments, and language unless the user explicitly asks to change them.\n" +
		"- Improve clarity, tone, grammar, and flow. Keep formatting and line breaks that matter.\n" +
		"- Return only the polished text. Do not add explanations, quotes, markdown fences, or a preamble.\n"
	if strings.TrimSpace(instruction) != "" {
		base += fmt.Sprintf("- Follow this user instruction: %s\n", strings.TrimSpace(instruction))
	}
	return fmt.Sprintf("%s\nText to polish:\n<text>\n%s\n</text>", base, text)
}

func (s *AIAssistService) translateDeepL(text, targetLang, authKey string) (string, error) {
	if authKey == "" {
		return "", fmt.Errorf("DeepL auth key is not configured")
	}

	client := newHTTPClient(30 * time.Second)

	values := url.Values{}
	values.Set("auth_key", authKey)
	values.Set("text", text)
	values.Set("target_lang", strings.ToUpper(targetLang))

	req, err := http.NewRequest(
		"POST",
		"https://api-free.deepl.com/v2/translate",
		strings.NewReader(values.Encode()),
	)
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("deepl request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("deepl API error (HTTP %d): %s", resp.StatusCode, string(respBody))
	}

	var result struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("parse deepl response: %w", err)
	}
	if len(result.Translations) == 0 {
		return "", fmt.Errorf("deepl returned no translations")
	}
	return result.Translations[0].Text, nil
}
