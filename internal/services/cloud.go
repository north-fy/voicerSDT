package services

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/north/voicer/internal/secrets"
)

// Set only at link time for the public binary. Never read a user-supplied endpoint.
var cloudURL string

const tokenName = "voicer-cloud-token"
const deviceName = "voicer-cloud-device"

type CloudAccount struct {
	Enabled bool   `json:"enabled"`
	ID      string `json:"id"`
	Expires int64  `json:"expires"`
	Seconds int    `json:"seconds"`
	Answers int    `json:"answers"`
	Message string `json:"message"`
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

type cloudTransport struct{ device string }

func (c cloudTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	if r.URL.Scheme != "https" || r.URL.User != nil || r.URL.Scheme+"://"+r.URL.Host != cloudURL || len(c.device) != 64 {
		return nil, errors.New("неверный адрес или устройство Voicer")
	}
	if r.URL.Path == "/v1/chat/completions" {
		r.URL.Path = "/v1/answer"
	}
	r.Header.Set("X-Device-ID", c.device)
	r.Header.Set("Idempotency-Key", randomHex(16))
	return http.DefaultTransport.RoundTrip(r)
}

func (s *AppService) cloudTransport() cloudTransport {
	device, _ := s.secrets.Get(deviceName)
	return cloudTransport{device}
}

func (s *AppService) cloudRequest(action, token string) CloudAccount {
	a := CloudAccount{Enabled: true}
	req, err := http.NewRequest(http.MethodPost, cloudURL+"/v1/"+action, nil)
	if err != nil {
		a.Message = "Ошибка адреса Voicer"
		return a
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := http.Client{Timeout: 12 * time.Second, Transport: s.cloudTransport(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		a.Message = "Нет связи с Voicer. Проверьте подключение."
		return a
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case 200:
		if json.NewDecoder(res.Body).Decode(&a) != nil {
			return CloudAccount{Enabled: true, Message: "Ошибка ответа Voicer"}
		}
	case 401, 403:
		a.Message = "Проверьте токен, срок действия и привязку к устройству."
	case 429:
		a.Message = "Слишком много попыток. Повторите через минуту."
	default:
		a.Message = "Сервис Voicer временно недоступен."
	}
	return a
}

func (s *AppService) Account() CloudAccount {
	if cloudURL == "" {
		return CloudAccount{}
	}
	token, err := s.secrets.Get(tokenName)
	if err != nil || token == "" {
		return CloudAccount{Enabled: true}
	}
	return s.cloudRequest("me", token)
}

func (s *AppService) Activate(token string) CloudAccount {
	s.accountMu.Lock()
	defer s.accountMu.Unlock()
	if cloudURL == "" {
		return CloudAccount{}
	}
	token = strings.TrimSpace(token)
	fail := CloudAccount{Enabled: true, Message: "Не удалось сохранить данные в хранилище системы."}
	if len(token) != 67 || !strings.HasPrefix(token, "vc_") {
		fail.Message = "Введите персональный токен Voicer."
		return fail
	}
	if _, err := s.secrets.Get(deviceName); errors.Is(err, secrets.ErrNotFound) {
		if s.secrets.Set(deviceName, randomHex(32)) != nil {
			return fail
		}
	} else if err != nil {
		return fail
	}
	a := s.cloudRequest("activate", token)
	if a.ID == "" {
		return a
	}
	// A revoked session can return to the sign-in screen without calling Logout.
	s.clearSession()
	if s.secrets.Set(tokenName, token) != nil {
		s.cloudRequest("logout", token)
		return fail
	}
	return a
}

func (s *AppService) clearSession() {
	s.Cancel()
	s.StopListening()
	s.mu.Lock()
	s.transcript = nil
	s.documents = nil
	s.lastError = nil
	s.answerID++
	s.answering = false
	s.mu.Unlock()
}

func (s *AppService) Logout() CloudAccount {
	s.accountMu.Lock()
	defer s.accountMu.Unlock()
	if cloudURL == "" {
		return CloudAccount{}
	}
	s.clearSession()
	token, _ := s.secrets.Get(tokenName)
	if token != "" {
		a := s.cloudRequest("logout", token)
		if a.Message != "" {
			return a
		}
		if err := s.secrets.Delete(tokenName); err != nil {
			return CloudAccount{Enabled: true, Message: "Не удалось удалить токен."}
		}
	}
	return CloudAccount{Enabled: true}
}
