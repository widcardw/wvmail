package services

import "testing"

// Existing configs only knew engine + LLM names. Reading one must fill the new
// per-operation selectors without changing what the user had chosen.
func TestNormalizeAIProviderSelectionsMigratesLegacyFields(t *testing.T) {
	cfg := TranslationConfig{
		DefaultEngine:       "llm",
		LLMConfigName:       "Work",
		LLMModel:            "gpt-5",
		PolishLLMConfigName: "Polish",
		PolishLLMModel:      "gpt-5-mini",
	}
	normalizeAIProviderSelections(&cfg)

	if cfg.TranslationProvider.Kind != "llm" || cfg.TranslationProvider.Name != "Work" || cfg.TranslationProvider.Model != "gpt-5" {
		t.Errorf("translation provider = %+v", cfg.TranslationProvider)
	}
	if cfg.SummaryProvider.Kind != "llm" || cfg.SummaryProvider.Name != "Work" {
		t.Errorf("summary provider = %+v", cfg.SummaryProvider)
	}
	if cfg.PolishProvider.Kind != "llm" || cfg.PolishProvider.Name != "Polish" || cfg.PolishProvider.Model != "gpt-5-mini" {
		t.Errorf("polish provider = %+v", cfg.PolishProvider)
	}
}

func TestNormalizeAIProviderSelectionsKeepsDeepLForTranslationOnly(t *testing.T) {
	cfg := TranslationConfig{DefaultEngine: "deepl", LLMConfigName: "Work", LLMModel: "gpt-5"}
	normalizeAIProviderSelections(&cfg)

	if cfg.TranslationProvider.Kind != "deepl" {
		t.Errorf("translation provider = %+v, want deepl", cfg.TranslationProvider)
	}
	if cfg.SummaryProvider.Kind != "llm" || cfg.SummaryProvider.Name != "Work" {
		t.Errorf("summary provider = %+v, want the LLM fallback", cfg.SummaryProvider)
	}
	if cfg.PolishProvider.Kind != "llm" {
		t.Errorf("polish provider = %+v, want llm", cfg.PolishProvider)
	}
}

func TestNormalizeAIProviderSelectionsKeepsPhase1PiChoice(t *testing.T) {
	cfg := TranslationConfig{
		LocalAgent: LocalAgentConfig{Enabled: true, Model: "deepseek/deepseek-flash"},
	}
	normalizeAIProviderSelections(&cfg)

	for name, provider := range map[string]AIProviderSelection{
		"translation": cfg.TranslationProvider,
		"summary":     cfg.SummaryProvider,
		"polish":      cfg.PolishProvider,
	} {
		if provider.Kind != "pi" || provider.Model != "deepseek/deepseek-flash" {
			t.Errorf("%s provider = %+v, want Pi with the saved model", name, provider)
		}
	}
}

func TestNormalizeAIProviderSelectionsDoesNotOverwriteExplicitChoice(t *testing.T) {
	explicit := AIProviderSelection{Kind: "llm", Name: "Work", Model: "gpt-5"}
	cfg := TranslationConfig{
		DefaultEngine:       "deepl",
		TranslationProvider: explicit,
		SummaryProvider:     explicit,
		PolishProvider:      explicit,
	}
	normalizeAIProviderSelections(&cfg)

	if cfg.TranslationProvider != explicit || cfg.SummaryProvider != explicit || cfg.PolishProvider != explicit {
		t.Errorf("explicit providers were overwritten: %+v", cfg)
	}
}

func TestAIProviderSelectionsRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	translation := AIProviderSelection{Kind: "pi", Model: "deepseek/deepseek-flash"}
	summary := AIProviderSelection{Kind: "llm", Name: "Work", Model: "gpt-5"}
	polish := AIProviderSelection{Kind: "llm", Name: "Polish", Model: "gpt-5-mini"}
	svc := &ConfigService{}
	if err := svc.SaveTranslationConfig(TranslationConfig{
		DefaultTargetLang:   "en",
		TranslationProvider: translation,
		SummaryProvider:     summary,
		PolishProvider:      polish,
		LocalAgent:          LocalAgentConfig{Enabled: true, Kind: "pi", BinaryPath: "/tmp/pi"},
	}); err != nil {
		t.Fatalf("SaveTranslationConfig: %v", err)
	}
	got, err := svc.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if got.TranslationConfig.TranslationProvider != translation {
		t.Errorf("translation provider = %+v", got.TranslationConfig.TranslationProvider)
	}
	if got.TranslationConfig.SummaryProvider != summary {
		t.Errorf("summary provider = %+v", got.TranslationConfig.SummaryProvider)
	}
	if got.TranslationConfig.PolishProvider != polish {
		t.Errorf("polish provider = %+v", got.TranslationConfig.PolishProvider)
	}
}
