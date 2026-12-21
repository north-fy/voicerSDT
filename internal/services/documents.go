package services

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/north/voicer/internal/prompt"
)

// SetDocuments replaces the session snapshot used by both UI and hotkey requests.
func (s *AppService) SetDocuments(docs []prompt.Document) error {
	if len(docs) > 5 {
		return errors.New("можно прикрепить до пяти файлов")
	}
	for _, d := range docs {
		if strings.TrimSpace(d.Name) == "" || utf8.RuneCountInString(d.Name) > 160 || strings.TrimSpace(d.Text) == "" || utf8.RuneCountInString(d.Text) > 100000 {
			return errors.New("проверьте имя и объём текста документа")
		}
	}
	s.mu.Lock()
	s.documents = append([]prompt.Document(nil), docs...)
	s.mu.Unlock()
	return nil
}
