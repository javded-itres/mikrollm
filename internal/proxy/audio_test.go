package proxy

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/javded-itres/mikrollm/internal/auth"
	"github.com/javded-itres/mikrollm/internal/domain"
	"github.com/javded-itres/mikrollm/internal/store"
)

func TestAudioProxyRewritesModelAndStreamsPCM(t *testing.T) {
	st, h, _, px, _ := setup(t)
	var gotSpeechModel, gotSpeechType string
	var gotSpeechBody string
	var gotTranscribeModel, gotLang string
	var gotFile []byte
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			w.WriteHeader(http.StatusOK)
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"gigaam-v3-e2e-rnnt"},{"id":"kokoro"}]}`))
		case "/v1/audio/speech":
			gotSpeechType = r.Header.Get("Content-Type")
			raw, _ := io.ReadAll(r.Body)
			gotSpeechBody = string(raw)
			var body struct {
				Model string `json:"model"`
			}
			_ = json.Unmarshal(raw, &body)
			gotSpeechModel = body.Model
			w.Header().Set("Content-Type", "audio/pcm")
			_, _ = w.Write([]byte{1, 2, 3, 4})
		case "/v1/audio/transcriptions":
			if err := r.ParseMultipartForm(maxAudioBody); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			gotTranscribeModel = r.FormValue("model")
			gotLang = r.FormValue("language")
			f, _, err := r.FormFile("file")
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			gotFile, _ = io.ReadAll(f)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"text":"привет"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(up.Close)
	id, err := st.UpsertBackend("voice", up.URL, true, 1, "vllm", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveModel(store.Model{
		Alias: "gigaam-v3-rnnt", UpstreamName: "gigaam-v3-e2e-rnnt", Enabled: true,
		BackendIDs: []int64{id}, Media: domain.InferMedia("gigaam-v3-rnnt", nil),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveModel(store.Model{
		Alias: "tts-1", UpstreamName: "kokoro", Enabled: true,
		BackendIDs: []int64{id}, Media: domain.InferMedia("tts-1", nil),
	}); err != nil {
		t.Fatal(err)
	}
	h.CheckOnce()
	plain, prefix, hash, err := auth.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertKey(store.APIKey{Name: "t", Prefix: prefix, KeyHash: hash, AllowedModels: []string{"*"}, Enabled: true}); err != nil {
		t.Fatal(err)
	}

	speech := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(`{"model":"tts-1","voice":"alloy","input":"да","response_format":"pcm"}`))
	speech.Header.Set("Authorization", "Bearer "+plain)
	srec := httptest.NewRecorder()
	px.AudioSpeech(srec, speech)
	if srec.Code != 200 || srec.Header().Get("Content-Type") != "audio/pcm" || !bytes.Equal(srec.Body.Bytes(), []byte{1, 2, 3, 4}) {
		t.Fatalf("speech %d %s %q", srec.Code, srec.Header().Get("Content-Type"), srec.Body.Bytes())
	}
	if gotSpeechModel != "kokoro" || gotSpeechType != "application/json" || !strings.Contains(gotSpeechBody, `"response_format":"pcm"`) {
		t.Fatalf("upstream speech model %q type %q body %s", gotSpeechModel, gotSpeechType, gotSpeechBody)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "voice.wav")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte("RIFF-wav")); err != nil {
		t.Fatal(err)
	}
	if err := mw.WriteField("model", "gigaam-v3-rnnt"); err != nil {
		t.Fatal(err)
	}
	if err := mw.WriteField("language", "ru"); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	tr := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", bytes.NewReader(buf.Bytes()))
	tr.Header.Set("Authorization", "Bearer "+plain)
	tr.Header.Set("Content-Type", mw.FormDataContentType())
	trec := httptest.NewRecorder()
	px.AudioTranscriptions(trec, tr)
	if trec.Code != 200 || !strings.Contains(trec.Body.String(), "привет") {
		t.Fatalf("transcribe %d %s", trec.Code, trec.Body.String())
	}
	if gotTranscribeModel != "gigaam-v3-e2e-rnnt" || gotLang != "ru" || string(gotFile) != "RIFF-wav" {
		t.Fatalf("upstream model %q lang %q file %q", gotTranscribeModel, gotLang, gotFile)
	}

	chat := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gigaam-v3-rnnt","messages":[]}`))
	chat.Header.Set("Authorization", "Bearer "+plain)
	crec := httptest.NewRecorder()
	px.ChatCompletions(crec, chat)
	if crec.Code != 400 || !strings.Contains(crec.Body.String(), "/v1/audio/transcriptions") {
		t.Fatalf("chat %d %s", crec.Code, crec.Body.String())
	}

	body, ct := multipartBody(t, "tts-1")
	wrong := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", bytes.NewReader(body))
	wrong.Header.Set("Authorization", "Bearer "+plain)
	wrong.Header.Set("Content-Type", ct)
	wrec := httptest.NewRecorder()
	px.AudioTranscriptions(wrec, wrong)
	if wrec.Code != 400 || !strings.Contains(wrec.Body.String(), "/v1/audio/speech") {
		t.Fatalf("wrong route %d %s", wrec.Code, wrec.Body.String())
	}
}

func TestAudioBodyLimit(t *testing.T) {
	st, h, _, px, _ := setup(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gigaam-v3-rnnt"}]}`))
	}))
	t.Cleanup(up.Close)
	id, err := st.UpsertBackend("voice", up.URL, true, 1, "vllm", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveModel(store.Model{
		Alias: "gigaam-v3-rnnt", UpstreamName: "gigaam-v3-rnnt", Enabled: true, BackendIDs: []int64{id},
	}); err != nil {
		t.Fatal(err)
	}
	h.CheckOnce()
	plain, prefix, hash, err := auth.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertKey(store.APIKey{Name: "t", Prefix: prefix, KeyHash: hash, AllowedModels: []string{"*"}, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", bytes.NewReader(bytes.Repeat([]byte("a"), maxAudioBody+1)))
	req.Header.Set("Authorization", "Bearer "+plain)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	rec := httptest.NewRecorder()
	px.AudioTranscriptions(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func multipartBody(t *testing.T, model string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("model", model); err != nil {
		t.Fatal(err)
	}
	fw, err := mw.CreateFormFile("file", "a.wav")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), mw.FormDataContentType()
}

func TestSpeechHubRelay(t *testing.T) {
	st, h, _, px, _ := setup(t)
	var gotPath string
	var gotReq map[string]any
	relay := "/v1/" + "relay" + "/npeer"
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotReq)
		// 4 bytes of PCM 'ABCD' -> base64 'QUJDRA=='
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":200,"content_type":"audio/pcm","body_b64":"QUJDRA=="}`))
	}))
	t.Cleanup(hub.Close)
	px.SetHubDial(fakeHubDial{url: hub.URL})
	if _, err := st.SaveModel(store.Model{
		Alias: "tts-hub", UpstreamName: "kokoro", Enabled: true,
		HubNodeID: "npeer", HubNodeName: "ams-1",
	}); err != nil {
		t.Fatal(err)
	}
	h.CheckOnce()
	plain, prefix, hash, err := auth.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertKey(store.APIKey{Name: "t", Prefix: prefix, KeyHash: hash, AllowedModels: []string{"*"}, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(`{"model":"tts-hub","input":"привет"}`))
	req.Header.Set("Authorization", "Bearer "+plain)
	rec := httptest.NewRecorder()
	px.AudioSpeech(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "audio/pcm" || !bytes.Equal(rec.Body.Bytes(), []byte("ABCD")) {
		t.Fatalf("speech %d %s %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Bytes())
	}
	if gotPath != relay+"/audio/speech" {
		t.Fatalf("path %s", gotPath)
	}
	if gotReq["model"] != "kokoro" || gotReq["content_type"] != "application/json" || gotReq["body_b64"] == "" {
		t.Fatalf("wrap %v", gotReq)
	}
}

func TestTranscriptionsHubRelay(t *testing.T) {
	st, h, _, px, _ := setup(t)
	var gotPath string
	var gotReq map[string]any
	relay := "/v1/" + "relay" + "/npeer"
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotReq)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content_type":"application/json","body_b64":"eyJ0ZXh0Ijoi0L/RgNC40LLQtdGIIiwicHJvY2Vzc2VkIjp0cnVlfQ=="}`))
	}))
	t.Cleanup(hub.Close)
	px.SetHubDial(fakeHubDial{url: hub.URL})
	if _, err := st.SaveModel(store.Model{
		Alias: "gigaam-hub", UpstreamName: "gigaam-v3-e2e-rnnt", Enabled: true,
		HubNodeID: "npeer", HubNodeName: "ams-1",
	}); err != nil {
		t.Fatal(err)
	}
	h.CheckOnce()
	plain, prefix, hash, err := auth.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertKey(store.APIKey{Name: "t", Prefix: prefix, KeyHash: hash, AllowedModels: []string{"*"}, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	body, ct := multipartBody(t, "gigaam-hub")
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+plain)
	req.Header.Set("Content-Type", ct)
	rec := httptest.NewRecorder()
	px.AudioTranscriptions(rec, req)
	expect := `{"text":"привеш","processed":true}`
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), expect) {
		t.Fatalf("transcribe %d %s", rec.Code, rec.Body.String())
	}
	if gotPath != relay+"/audio/transcriptions" {
		t.Fatalf("path %s", gotPath)
	}
	if gotReq["model"] != "gigaam-v3-e2e-rnnt" || gotReq["body_b64"] == "" {
		t.Fatalf("wrap %v", gotReq)
	}
}

