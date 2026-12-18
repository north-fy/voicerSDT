// Package prompt builds the system and user messages for interview answers.
package prompt

import (
	"fmt"
	"strings"
)

// Context is the candidate profile configured in the overlay.
type Context struct {
	Topic        string
	Skills       string
	CustomPrompt string
	Language     string
	Style        string
}

// Defaults keep answers predictable when the settings are empty.
const (
	DefaultTopic    = "техническое собеседование"
	DefaultLanguage = "ru"
	DefaultStyle    = "кратко, структурированно, готовыми к произнесению фразами"
)

// Build returns the system prompt and the user message for the transcript tail.
// Turns are chronological and may include fragments of the same question.
func Build(ctx Context, turns []string) (system, user string) {
	topic := strings.TrimSpace(ctx.Topic)
	if topic == "" {
		topic = DefaultTopic
	}
	skills := strings.TrimSpace(ctx.Skills)
	if skills == "" {
		skills = "не указаны"
	}
	instructions := strings.TrimSpace(ctx.CustomPrompt)
	if instructions == "" {
		instructions = "нет дополнительных инструкций"
	}
	language := strings.TrimSpace(ctx.Language)
	if language == "" {
		language = DefaultLanguage
	}
	style := strings.TrimSpace(ctx.Style)
	if style == "" {
		style = DefaultStyle
	}

	system = fmt.Sprintf(`Ты — ассистент кандидата на техническом собеседовании.
Отвечай от первого лица, кратко и структурированно, готовыми к произнесению фразами.
Не выдумывай опыт, которого нет в профиле. Если данных не хватает — предложи честную
формулировку, а не вымышленный факт.
Не пересказывай вопрос, сразу отвечай по существу.

Тема: %s
Навыки: %s
Дополнительные инструкции: %s
Язык ответа: %s
Формат: %s`, topic, skills, instructions, language, style)

	cleaned := make([]string, 0, len(turns))
	for _, turn := range turns {
		if text := strings.TrimSpace(turn); text != "" {
			cleaned = append(cleaned, text)
		}
	}
	if len(cleaned) == 0 {
		return system, "Вопрос пока не сформулирован."
	}

	var b strings.Builder
	b.WriteString("Ниже — последние реплики собеседования (по порядку). ")
	b.WriteString("Найди последний содержательный вопрос или просьбу. Объедини его части, если он разбит между репликами. Учитывай предыдущие фразы для контекста и уточнений. Игнорируй завершающие слова-паразиты и подтверждения. Учитывай смысл даже без вопросительного знака. Если вопрос неясен, попроси уточнить.\n\n")
	for i, turn := range cleaned {
		fmt.Fprintf(&b, "%d. %s\n", i+1, turn)
	}
	b.WriteString("\nОтветь на последний вопрос собеседника.")
	return system, b.String()
}
