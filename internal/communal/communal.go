package communal

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/javded-itres/mikrollm/internal/auth"
	"github.com/javded-itres/mikrollm/internal/store"
)

type Service struct {
	Store *store.Store
}

func (s *Service) Mount(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/communal/register", s.register)
	mux.HandleFunc("GET /v1/communal/confirm", s.confirm)
	mux.HandleFunc("POST /v1/communal/claim", s.claim)
}

func (s *Service) register(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.Store.CommunalSettings()
	if err != nil || !cfg.Enabled {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "коммунальный хаб выключен"})
		return
	}
	var body struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "неверный запрос"})
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if !strings.Contains(email, "@") || strings.ContainsAny(email, " \t") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "нужна электронная почта"})
		return
	}
	existing, err := s.Store.CommunalUserByEmail(email)
	if err == nil && existing.Blocked {
		writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "адрес заблокирован"})
		return
	}
	token, code, err := newSecrets()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "не удалось выпустить код"})
		return
	}
	if err := s.Store.UpsertCommunalPending(email, token, auth.HashKey(code), time.Now().Add(20*time.Minute)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "не удалось записать регистрацию"})
		return
	}
	link := strings.TrimRight(publicBase(cfg, r), "/") + "/v1/communal/confirm?token=" + token
	subject := "Подтверждение почты Holix"
	text := "Подтвердите почту по ссылке:\n" + link + "\n\nКод для Holix Desktop: " + code + "\nКод действует 20 минут."
	if err == nil && existing.ID > 0 && existing.Verified {
		subject = "Вход в Holix Desktop"
		text = "Кто-то запрашивает ключ для этого адреса.\nПодтвердите вход:\n" + link + "\n\nКод: " + code + "\nКод действует 20 минут. Старый ключ в клиенте будет заменён."
	}
	if err := sendMail(cfg, email, subject, text); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "письмо не отправлено: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "need": "code"})
}

func (s *Service) confirm(w http.ResponseWriter, r *http.Request) {
	email, err := s.Store.ConfirmCommunalEmail(r.URL.Query().Get("token"))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err != nil || email == "" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("<p>Ссылка недействительна или уже использована.</p>"))
		return
	}
	_, _ = w.Write([]byte("<p>Почта " + html.EscapeString(email) + " подтверждена. Введите код из письма в Holix Desktop.</p>"))
}

func (s *Service) claim(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.Store.CommunalSettings()
	if err != nil || !cfg.Enabled {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "коммунальный хаб выключен"})
		return
	}
	var body struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "неверный запрос"})
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	code := strings.TrimSpace(body.Code)
	hash, exp, verified, blocked, err := s.Store.CommunalCode(email)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "сначала запросите код"})
		return
	}
	if blocked {
		writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "адрес заблокирован"})
		return
	}
	if !verified {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "сначала подтвердите почту по ссылке"})
		return
	}
	until, _ := time.Parse(time.RFC3339, exp)
	if hash == "" || auth.HashKey(code) != hash || time.Now().After(until) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "код неверный или истёк"})
		return
	}
	plain, prefix, keyHash, err := auth.GenerateKey()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "не удалось выпустить ключ"})
		return
	}
	models, _ := s.Store.SharedModelAliases()
	if len(models) == 0 {
		models = []string{"__no_shared_models__"}
	}
	user, _ := s.Store.CommunalUserByEmail(email)
	if user.KeyID > 0 {
		_ = s.Store.DeleteKey(user.KeyID)
	}
	id, err := s.Store.InsertKey(store.APIKey{
		Name: "communal:" + email, Prefix: prefix, KeyHash: keyHash, AllowedModels: models, Enabled: true,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "не удалось сохранить ключ"})
		return
	}
	if err := s.Store.SetCommunalKey(email, id, prefix); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "не удалось привязать ключ"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "key": plain, "models": models})
}

func newSecrets() (token, code string, err error) {
	buf := make([]byte, 24)
	if _, err = rand.Read(buf); err != nil {
		return
	}
	token = fmt.Sprintf("%x", buf)
	n := make([]byte, 4)
	if _, err = rand.Read(n); err != nil {
		return
	}
	value := int(n[0])<<16 | int(n[1])<<8 | int(n[2])
	code = fmt.Sprintf("%06d", value%1000000)
	return
}

func publicBase(cfg store.CommunalSettings, r *http.Request) string {
	if strings.TrimSpace(cfg.PublicURL) != "" {
		return strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if forwarded := r.Header.Get("X-Forwarded-Proto"); forwarded != "" {
		scheme = strings.TrimSpace(strings.Split(forwarded, ",")[0])
	}
	return scheme + "://" + r.Host
}

func sendMail(cfg store.CommunalSettings, to, subject, body string) error {
	host := strings.TrimSpace(cfg.SMTPHost)
	if host == "" || strings.TrimSpace(cfg.SMTPFrom) == "" {
		return fmt.Errorf("почта шлюза не настроена")
	}
	port := cfg.SMTPPort
	if port == 0 {
		port = 587
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	msg := []byte("From: " + cfg.SMTPFrom + "\r\nTo: " + to + "\r\nSubject: " + subject + "\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n" + body + "\r\n")
	var auth smtp.Auth
	if cfg.SMTPUser != "" {
		auth = smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPass, host)
	}
	if port == 465 {
		conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: host})
		if err != nil {
			return err
		}
		client, err := smtp.NewClient(conn, host)
		if err != nil {
			return err
		}
		defer client.Close()
		if auth != nil {
			if err := client.Auth(auth); err != nil {
				return err
			}
		}
		if err := client.Mail(cfg.SMTPFrom); err != nil {
			return err
		}
		if err := client.Rcpt(to); err != nil {
			return err
		}
		wc, err := client.Data()
		if err != nil {
			return err
		}
		if _, err := wc.Write(msg); err != nil {
			return err
		}
		return wc.Close()
	}
	return smtp.SendMail(addr, auth, cfg.SMTPFrom, []string{to}, msg)
}

func writeJSON(w http.ResponseWriter, status int, payload map[string]any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
