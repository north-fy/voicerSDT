package prompt

import (
	"strings"
	"testing"
)

func TestBuildIncludesContext(t *testing.T) {
	system, user := Build(Context{
		Topic:        "Go backend, senior",
		Skills:       "Go, PostgreSQL, gRPC",
		CustomPrompt: "Без воды",
		Language:     "ru",
		Style:        "кратко",
	}, []string{"Расскажи про горутины", "А чем отличается от потоков?"})

	for _, want := range []string{"Go backend, senior", "Go, PostgreSQL, gRPC", "Без воды", "Язык ответа: ru", "Формат: кратко"} {
		if !strings.Contains(system, want) {
			t.Errorf("system prompt does not contain %q:\n%s", want, system)
		}
	}
	if !strings.Contains(user, "1. Расскажи про горутины") || !strings.Contains(user, "2. А чем отличается от потоков?") {
		t.Fatalf("user message is missing numbered turns:\n%s", user)
	}
	if !strings.Contains(user, "Ответь на последний вопрос собеседника") {
		t.Fatalf("user message is missing the answer instruction:\n%s", user)
	}
}

func TestBuildDefaults(t *testing.T) {
	system, user := Build(Context{}, []string{"  ", ""})

	for _, want := range []string{DefaultTopic, "не указаны", "нет дополнительных инструкций", "Язык ответа: ru", DefaultStyle} {
		if !strings.Contains(system, want) {
			t.Errorf("system prompt does not contain %q:\n%s", want, system)
		}
	}
	if user != "Вопрос пока не сформулирован." {
		t.Fatalf("user = %q", user)
	}
}

func TestBuildLimitsToProvidedTurns(t *testing.T) {
	turns := make([]string, 0, 12)
	for i := 0; i < 12; i++ {
		turns = append(turns, "реплика")
	}
	_, user := Build(Context{}, turns)
	if got := strings.Count(user, ". реплика"); got != 12 {
		t.Fatalf("turn count = %d, want 12", got)
	}
	// The builder itself does not trim the tail; the service does. It must not
	// silently drop the last (question) turn.
	if !strings.HasSuffix(strings.TrimSpace(user), "Ответь на последний вопрос собеседника.") {
		t.Fatalf("user message does not end with the instruction:\n%s", user)
	}
}
