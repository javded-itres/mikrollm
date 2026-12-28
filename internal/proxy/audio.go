package proxy

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	neturl "net/url"
	"strings"
	"time"

	"github.com/javded-itres/mikrollm/internal/auth"
	"github.com/javded-itres/mikrollm/internal/domain"
)

// maxAudioBody is the largest recognition upload the gateway holds.
// RouterOS memory-high is 64M, and the multipart copy exists twice while the
// model field is rewritten.
const maxAudioBody = 8 << 20

// AudioTranscriptions is OpenAI POST /v1/audio/transcriptions (multipart).
func (p *Proxy) AudioTranscriptions(w http.ResponseWriter, r *http.Request) {
	p.serveAudio(w, r, true)
}

// AudioSpeech is OpenAI POST /v1/audio/speech. The response is streamed as the
// upstream sent it (pcm, wav, or mp3).
func (p *Proxy) AudioSpeech(w http.ResponseWriter, r *http.Request) {
	p.serveAudio(w, r, false)
}

func (p *Proxy) serveAudio(w http.ResponseWriter, r *http.Request, transcribe bool) {
	k, ok := p.requireKey(w, r)
	if !ok {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxAudioBody+1))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"message": "read body"}})
		return
	}
	if len(body) > maxAudioBody {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": map[string]any{"message": "audio body exceeds 8 MiB"}})
		return
	}
	var model string
	var payload []byte
	var contentType string
	if transcribe {
		model, err = multipartModel(body, r.Header.Get("Content-Type"))
		if err != nil || strings.TrimSpace(model) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"message": "multipart field model is required"}})
			return
		}
	} else {
		var req struct {
			Model string `json:"model"`
			Input string `json:"input"`
		}
		if json.Unmarshal(body, &req) != nil || strings.TrimSpace(req.Model) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"message": "model is required"}})
			return
		}
		if strings.TrimSpace(req.Input) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"message": "input is required"}})
			return
		}
		model = strings.TrimSpace(req.Model)
	}
	if k.ID != 0 {
		p.st.TouchKey(k.ID)
	}
	if !auth.ModelAllowed(k, model) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": map[string]any{"message": "model not allowed for this key"}})
		return
	}
	if msg := audioRouteError(p.exclusiveMedia(model), transcribe); msg != "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{
			"message": msg,
			"type":    "invalid_request_error",
			"param":   "model",
		}})
		return
	}
	b, upstream, err := p.pick(model)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": map[string]any{"message": err.Error()}})
		return
	}
	if b.KindNorm() == domain.KindHub {
		start := time.Now()
		p.health.Inc(b.ID)
		p.forwardAudioHub(r.Context(), w, k, b, upstream, model, body, r.Header.Get("Content-Type"), transcribe, start)
		p.health.Dec(b.ID)
		return
	}
	path := "/v1/audio/speech"
	if transcribe {
		path = "/v1/audio/transcriptions"
		payload, contentType, err = repackMultipartModel(body, r.Header.Get("Content-Type"), upstream)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"message": err.Error()}})
			return
		}
	} else {
		payload = rewriteModel(body, upstream)
		contentType = "application/json"
	}
	start := time.Now()
	p.health.Inc(b.ID)
	defer p.health.Dec(b.ID)
	httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, strings.TrimRight(b.BaseURL, "/")+path, bytes.NewReader(payload))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": map[string]any{"message": err.Error()}})
		return
	}
	httpReq.Header.Set("Content-Type", contentType)
	httpReq.ContentLength = int64(len(payload))
	domain.ApplyUpstreamHeaders(httpReq.Header, b)
	resp, err := p.client.Do(httpReq)
	if err != nil {
		p.st.Log(k.Prefix, model, b.Name, 502, time.Since(start), 0, domain.TokenUsage{})
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": map[string]any{"message": err.Error()}})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		p.st.Log(k.Prefix, model, b.Name, resp.StatusCode, time.Since(start), int64(len(errBody)), domain.TokenUsage{})
		ct := resp.Header.Get("Content-Type")
		if ct == "" {
			ct = "application/json"
		}
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(errBody)
		return
	}
	nout := writeAudioBody(w, resp)
	p.st.Log(k.Prefix, model, b.Name, resp.StatusCode, time.Since(start), nout, domain.TokenUsage{})
}

func audioRouteError(kind string, transcribe bool) string {
	switch kind {
	case domain.MediaSpeech:
		if transcribe {
			return "Это модель синтеза. Используйте POST /v1/audio/speech, не распознавание."
		}
	case domain.MediaTranscribe:
		if !transcribe {
			return "Это модель распознавания. Используйте POST /v1/audio/transcriptions, не синтез."
		}
	case domain.MediaVideo:
		return "Это видео-модель. Используйте POST /v1/videos."
	case domain.MediaImage:
		return "Это модель картинок. Используйте POST /v1/images/generations."
	case domain.MediaEmbed:
		return "Это модель эмбеддингов. Используйте POST /v1/embeddings."
	case domain.MediaDecision:
		return "Это decision-модель Jev. Используйте POST /v1/systemone."
	}
	return ""
}

func writeAudioBody(w http.ResponseWriter, resp *http.Response) int64 {
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	code := resp.StatusCode
	if code == 0 {
		code = http.StatusOK
	}
	w.WriteHeader(code)
	n, _ := io.Copy(w, resp.Body)
	return n
}

func multipartModel(body []byte, contentType string) (string, error) {
	r, err := multipartReader(body, contentType)
	if err != nil {
		return "", err
	}
	for {
		part, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		if part.FormName() == "model" && part.FileName() == "" {
			raw, _ := io.ReadAll(io.LimitReader(part, 1<<20))
			return strings.TrimSpace(string(raw)), nil
		}
		_, _ = io.Copy(io.Discard, part)
	}
}

func repackMultipartModel(body []byte, contentType, upstream string) ([]byte, string, error) {
	r, err := multipartReader(body, contentType)
	if err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for {
		part, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, "", err
		}
		slurp, err := io.ReadAll(io.LimitReader(part, maxAudioBody+1))
		if err != nil {
			return nil, "", err
		}
		if len(slurp) > maxAudioBody {
			return nil, "", errors.New("audio part exceeds 8 MiB")
		}
		if part.FormName() == "model" && part.FileName() == "" {
			val := upstream
			if strings.TrimSpace(val) == "" {
				val = strings.TrimSpace(string(slurp))
			}
			fw, err := w.CreateFormField("model")
			if err != nil {
				return nil, "", err
			}
			if _, err := fw.Write([]byte(val)); err != nil {
				return nil, "", err
			}
			continue
		}
		h := part.Header
		fw, err := w.CreatePart(h)
		if err != nil {
			return nil, "", err
		}
		if _, err := fw.Write(slurp); err != nil {
			return nil, "", err
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

func multipartReader(body []byte, contentType string) (*multipart.Reader, error) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || !strings.HasPrefix(mediaType, "multipart/") {
		return nil, errors.New("Content-Type must be multipart/form-data")
	}
	boundary := params["boundary"]
	if boundary == "" {
		return nil, errors.New("multipart boundary required")
	}
	return multipart.NewReader(bytes.NewReader(body), boundary), nil
}

// audioRelayResponse is what a hub peer returns for /v1/relay/{node}/audio/*.
// Audio bytes are base64 because the hub relay path is JSON-only.
type audioRelayResponse struct {
	Status      int    `json:"status,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	BodyB64     string `json:"body_b64,omitempty"`
	Error       any    `json:"error,omitempty"`
}

// forwardAudioHub relays POST /v1/audio/speech|transcriptions to a hub peer.
// The request is wrapped as {"model": upstream, "content_type", "body_b64"};
// the peer runs its local handler with the relay secret and answers with a
// base64 body, which we stream back verbatim to the caller.
func (p *Proxy) forwardAudioHub(ctx context.Context, w http.ResponseWriter, k domain.APIKey, b domain.Backend, upstream, requested string, body []byte, contentType string, transcribe bool, start time.Time) {
	if p.hub == nil || strings.TrimSpace(p.hub.URL()) == "" {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": map[string]any{"message": "hub is not configured"}})
		return
	}
	var payload []byte
	if transcribe {
		ct := contentType
		if repacked, ct2, err := repackMultipartModel(body, ct, upstream); err == nil {
			payload, contentType = repacked, ct2
		} else {
			payload = body
		}
	} else {
		contentType = "application/json"
		payload = rewriteModel(body, upstream)
	}
	wrap, _ := json.Marshal(map[string]any{
		"model":        upstream,
		"content_type": contentType,
		"body_b64":     base64.StdEncoding.EncodeToString(payload),
	})
	u := strings.TrimRight(p.hub.URL(), "/") + "/v1/relay/" + neturl.PathEscape(b.BaseURL) + "/audio/"
	if transcribe {
		u += "transcriptions"
	} else {
		u += "speech"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(wrap))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": map[string]any{"message": err.Error()}})
		return
	}
	req.Header.Set("Content-Type", "application/json")
	p.setHubAuth(req)
	resp, err := p.client.Do(req)
	if err != nil {
		p.st.Log(k.Prefix, requested, b.Name, 502, time.Since(start), 0, domain.TokenUsage{})
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": map[string]any{"message": err.Error()}})
		return
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode >= 400 {
		p.st.Log(k.Prefix, requested, b.Name, resp.StatusCode, time.Since(start), int64(len(out)), domain.TokenUsage{})
		ct := resp.Header.Get("Content-Type")
		if ct == "" {
			ct = "application/json"
		}
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(out)
		return
	}
	var rr audioRelayResponse
	ct := "application/octet-stream"
	var audio []byte
	if json.Unmarshal(out, &rr) == nil && (rr.BodyB64 != "" || rr.Error != nil) {
		if rr.Error != nil {
			code := rr.Status
			if code == 0 {
				code = http.StatusBadGateway
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			errj, _ := json.Marshal(map[string]any{"error": rr.Error})
			_, _ = w.Write(errj)
			p.st.Log(k.Prefix, requested, b.Name, code, time.Since(start), int64(len(errj)), domain.TokenUsage{})
			return
		}
		audio, err = base64.StdEncoding.DecodeString(rr.BodyB64)
		if err != nil {
			p.st.Log(k.Prefix, requested, b.Name, 502, time.Since(start), 0, domain.TokenUsage{})
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": map[string]any{"message": "bad audio relay body"}})
			return
		}
		if rr.ContentType != "" {
			ct = rr.ContentType
		}
	} else {
		// Peer answered with the raw audio body (no wrapper).
		audio = out
		if respct := resp.Header.Get("Content-Type"); respct != "" {
			ct = respct
		}
	}
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(http.StatusOK)
	n, _ := w.Write(audio)
	p.st.Log(k.Prefix, requested, b.Name, http.StatusOK, time.Since(start), int64(n), domain.TokenUsage{})
}
