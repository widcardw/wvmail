package services

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// writeFakePi creates a POSIX shell script that behaves like the small part of
// Pi we call. The real binary is never needed for these tests.
func writeFakePi(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fake agent is POSIX-only")
	}
	path := filepath.Join(t.TempDir(), "pi")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("write fake pi: %v", err)
	}
	return path
}

func TestPiCompletionRunsToolLessOneShot(t *testing.T) {
	argsPath := filepath.Join(t.TempDir(), "args")
	stdinPath := filepath.Join(t.TempDir(), "stdin")
	t.Setenv("PI_TEST_ARGS", argsPath)
	t.Setenv("PI_TEST_STDIN", stdinPath)
	bin := writeFakePi(t, `printf '%s\n' "$@" > "$PI_TEST_ARGS"
cat > "$PI_TEST_STDIN"
printf 'translated text'
`)

	got, err := (piCompletion{path: bin, model: "deepseek/deepseek-flash", timeout: 5 * time.Second}).Complete("hello", 0)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got != "translated text" {
		t.Errorf("answer = %q, want the fake agent's output", got)
	}

	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatalf("read recorded args: %v", err)
	}
	for _, required := range []string{
		"--print",
		"--no-session",
		"--no-tools",
		"--no-extensions",
		"--no-mcp",
		"--no-skills",
		"--no-context-files",
		"--no-prompt-templates",
		"--system-prompt",
		"--model",
		"deepseek/deepseek-flash",
	} {
		if !strings.Contains(string(args), required) {
			t.Errorf("args %q missing %q", args, required)
		}
	}
	stdin, err := os.ReadFile(stdinPath)
	if err != nil {
		t.Fatalf("read recorded stdin: %v", err)
	}
	if string(stdin) != "hello" {
		t.Errorf("stdin = %q, want the prompt", stdin)
	}
}

func TestPiCompletionTimesOut(t *testing.T) {
	bin := writeFakePi(t, "sleep 2\nprintf 'late'\n")
	_, err := (piCompletion{path: bin, timeout: 50 * time.Millisecond}).Complete("hello", 0)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("Complete error = %v, want a timeout", err)
	}
}

func TestPiCompletionRejectsEmptyOutput(t *testing.T) {
	bin := writeFakePi(t, "exit 0\n")
	_, err := (piCompletion{path: bin, timeout: 2 * time.Second}).Complete("hello", 0)
	if err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("Complete error = %v, want an empty-answer error", err)
	}
}

func TestDetectPiReadsVersion(t *testing.T) {
	bin := writeFakePi(t, "printf '1.2.3\\n'\n")
	info := detectPi(bin)
	if !info.Available {
		t.Fatalf("detectPi = %+v, want available", info)
	}
	if info.Version != "1.2.3" {
		t.Errorf("version = %q, want 1.2.3", info.Version)
	}
}

func TestTestPiProbesBinaryAndPrompt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	bin := writeFakePi(t, "printf '1.2.3\\n'\n")

	info, err := NewAIAssistService(&ConfigService{}).TestPi(bin, "")
	if err != nil {
		t.Fatalf("TestPi: %v", err)
	}
	if !info.Available {
		t.Fatalf("TestPi = %+v, want available", info)
	}
	if !strings.Contains(info.Message, "responded") {
		t.Errorf("message = %q, want a successful probe report", info.Message)
	}
}

func TestListPiModelsParsesCatalog(t *testing.T) {
	bin := writeFakePi(t, `printf 'provider  model  context\nopenai  gpt-5  400K\ndeepseek  deepseek-flash  1M\n'`)
	models, err := listPiModels(bin)
	if err != nil {
		t.Fatalf("listPiModels: %v", err)
	}
	want := []string{"deepseek/deepseek-flash", "openai/gpt-5"}
	if len(models) != len(want) {
		t.Fatalf("models = %v, want %v", models, want)
	}
	for i := range want {
		if models[i] != want[i] {
			t.Errorf("models[%d] = %q, want %q", i, models[i], want[i])
		}
	}
}

func TestAIAssistRequestCanChoosePiOverSavedDefault(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	bin := writeFakePi(t, "printf 'pi request'\n")

	cfg := &ConfigService{}
	if err := cfg.SaveConfig(AppConfig{
		TranslationConfig: TranslationConfig{
			DefaultTargetLang: "zh-CN",
			TranslationProvider: AIProviderSelection{
				Kind: "llm", Name: "main", Model: "model-a",
			},
			LocalAgent: LocalAgentConfig{Enabled: true, Kind: "pi", BinaryPath: bin},
		},
		LLMConfigs: []LLMConfig{{
			Name: "main", Provider: "custom", BaseURL: "http://127.0.0.1:1", Model: "model-a",
		}},
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	got, err := NewAIAssistService(cfg).TranslateText(AIAssistRequest{
		Text:     "hello",
		Engine:   "pi",
		LLMModel: "deepseek/deepseek-flash",
	})
	if err != nil {
		t.Fatalf("TranslateText: %v", err)
	}
	if got != "pi request" {
		t.Errorf("translation = %q, want the requested Pi provider", got)
	}
}

func TestAIAssistAllOperationsUseConfiguredPi(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	bin := writeFakePi(t, "printf 'pi answer'\n")

	cfg := &ConfigService{}
	if err := cfg.SaveTranslationConfig(TranslationConfig{
		DefaultTargetLang: "zh-CN",
		LocalAgent: LocalAgentConfig{
			Enabled:    true,
			Kind:       "pi",
			BinaryPath: bin,
		},
	}); err != nil {
		t.Fatalf("SaveTranslationConfig: %v", err)
	}

	service := NewAIAssistService(cfg)
	calls := map[string]func() (string, error){
		"translate": func() (string, error) {
			return service.TranslateText(AIAssistRequest{Text: "hello", TargetLang: "en"})
		},
		"summary": func() (string, error) {
			return service.SummarizeText(AIAssistRequest{Text: "a long email"})
		},
		"polish": func() (string, error) {
			return service.PolishText(AIAssistRequest{Text: "draft", Instruction: "shorter"})
		},
	}
	for name, call := range calls {
		got, err := call()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != "pi answer" {
			t.Errorf("%s = %q, want the Pi answer", name, got)
		}
	}
}

func TestPiEnvAddsManagedNodeToPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX PATH check")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	nodePath := filepath.Join(home, ".local", "share", "fnm", "aliases", "default", "bin", "node")
	if err := os.MkdirAll(filepath.Dir(nodePath), 0o755); err != nil {
		t.Fatalf("mkdir node dir: %v", err)
	}
	if err := os.WriteFile(nodePath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write fake node: %v", err)
	}

	env := piEnv()
	pathValue := ""
	for _, entry := range env {
		if strings.HasPrefix(entry, "PATH=") {
			pathValue = strings.TrimPrefix(entry, "PATH=")
		}
	}
	if !pathHasDir(pathValue, filepath.Dir(nodePath)) {
		t.Fatalf("PATH %q does not contain %q", pathValue, filepath.Dir(nodePath))
	}
}
