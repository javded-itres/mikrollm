package communal

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"html/template"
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
	page := confirmPage{OK: err == nil && email != "", Email: email}
	if !page.OK {
		w.WriteHeader(http.StatusBadRequest)
	}
	_ = confirmHTML.Execute(w, page)
}

type confirmPage struct {
	OK    bool
	Email string
}

var confirmHTML = template.Must(template.New("confirm").Parse(`<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>MikroLLM Hub</title>
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=IBM+Plex+Mono:wght@400&family=IBM+Plex+Sans:wght@400;600&family=IBM+Plex+Serif:wght@600&display=swap" rel="stylesheet">
<style>
  :root { --bg:#16181d; --paper:#1e222a; --ink:#ece7dc; --mute:#8a8478; --line:#2c313c; --led:#f0b429; --patina:#6aa8b8; --bad:#d46a6a; --ok:#7cbc7a; }
  * { box-sizing: border-box; }
  html, body { margin: 0; min-height: 100%; }
  body { background: var(--bg); color: var(--ink); font: 16px/1.5 "IBM Plex Sans", ui-sans-serif, system-ui, sans-serif; }
  a { color: var(--patina); text-decoration: none; }
  a:hover { text-decoration: underline; }
  .shell { max-width: 1080px; margin: 0 auto; padding: 1.4rem 1.2rem 4rem; }
  .top { display: flex; align-items: baseline; justify-content: space-between; gap: 1rem; padding-bottom: .9rem; border-bottom: 1px solid var(--line); margin-bottom: 1.4rem; }
  .mark { font-family: "IBM Plex Serif", Georgia, serif; font-size: 1.35rem; font-weight: 600; color: var(--ink); letter-spacing: -.02em; }
  .nav { display: flex; gap: 1rem; color: var(--mute); font-size: .92rem; }
  h1 { font-family: "IBM Plex Serif", Georgia, serif; font-weight: 600; font-size: clamp(1.6rem, 3vw, 2.2rem); margin: 0 0 .4rem; letter-spacing: -.03em; }
  .lede { color: var(--mute); max-width: 40rem; margin: 0 0 1.4rem; }
  .card { max-width: 40rem; background: var(--paper); border: 1px solid var(--line); padding: 1.1rem 1.2rem; }
  .led { display: inline-block; width: .55rem; height: .55rem; border-radius: 50%; background: var(--ok); margin-right: .45rem; box-shadow: 0 0 8px color-mix(in srgb, var(--ok) 50%, transparent); vertical-align: middle; }
  .card.bad .led { background: var(--bad); box-shadow: 0 0 8px color-mix(in srgb, var(--bad) 45%, transparent); }
  .mail { font-family: "IBM Plex Mono", ui-monospace, Menlo, monospace; color: var(--ink); }
  .next { margin: .8rem 0 0; color: var(--mute); }
</style>
</head>
<body>
<div class="shell">
  <header class="top">
    <a class="mark" href="/">MikroLLM Hub</a>
    <nav class="nav"><a href="/">Каталог</a><a href="/join">Подключение</a></nav>
  </header>
  {{if .OK}}
  <h1>Почта подтверждена</h1>
  <p class="lede">Адрес принят. Вернитесь в Holix Desktop и введите код из письма.</p>
  <div class="card"><span class="led"></span><span class="mail">{{.Email}}</span><p class="next">Код действует 20 минут. После ввода клиент запишет бессрочный ключ.</p></div>
  {{else}}
  <h1>Ссылка недействительна</h1>
  <p class="lede">Подтверждение уже использовано или срок ссылки истёк. Запросите письмо ещё раз в Holix Desktop.</p>
  <div class="card bad"><span class="led"></span>Код не был подтверждён.</div>
  {{end}}
</div>
</body>
</html>
`))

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
