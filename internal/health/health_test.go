package health

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/javded-itres/mikrollm/internal/domain"
)

type staticBackends []domain.Backend

func (s staticBackends) ListBackends() ([]domain.Backend, error) { return s, nil }
func (s staticBackends) GetBackend(id int64) (domain.Backend, error) {
	for _, b := range s {
		if b.ID == id {
			return b, nil
		}
	}
	return domain.Backend{}, http.ErrNoLocation
}

func TestProbeVLLM(t *testing.T) {
	var sawAuth string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/health":
			w.WriteHeader(200)
		case "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]string{{"id": "Qwen/Qwen2.5-7B-Instruct"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(up.Close)
	b := domain.Backend{ID: 1, Name: "gpu", BaseURL: up.URL, Kind: "vllm", Token: "abc", Enabled: true}
	c := New(staticBackends{b}, up.Client())
	c.CheckOnce()
	st := c.Get(1)
	if !st.Healthy {
		t.Fatalf("unhealthy: %s", st.Error)
	}
	if len(st.Models) != 1 || st.Models[0] != "Qwen/Qwen2.5-7B-Instruct" {
		t.Fatalf("models %+v", st.Models)
	}
	if len(st.Running) != 1 {
		t.Fatalf("vllm models should count as running %+v", st.Running)
	}
	if sawAuth != "Bearer abc" {
		t.Fatalf("auth %q", sawAuth)
	}
}

func TestProbeLMStudio(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/models" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"models": []map[string]any{
				{"key": "ibm/granite-4-micro", "size_bytes": 100, "loaded_instances": []any{}},
				{"key": "qwen/qwen3", "size_bytes": 200, "loaded_instances": []any{map[string]any{"id": "1"}}},
			},
		})
	}))
	t.Cleanup(up.Close)
	b := domain.Backend{ID: 2, Name: "lms", BaseURL: up.URL, Kind: "lmstudio", Enabled: true}
	c := New(staticBackends{b}, up.Client())
	c.CheckOnce()
	st := c.Get(2)
	if !st.Healthy {
		t.Fatalf("unhealthy: %s", st.Error)
	}
	if len(st.Models) != 2 {
		t.Fatalf("models %+v", st.Models)
	}
	if len(st.Running) != 1 || st.Running[0] != "qwen/qwen3" {
		t.Fatalf("running %+v", st.Running)
	}
	if st.Sizes["ibm/granite-4-micro"] != 100 {
		t.Fatalf("sizes %+v", st.Sizes)
	}
}

func TestProbeOpenRouter(t *testing.T) {
	var sawAuth, sawKey, sawModels, sawReferer, sawUA string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		sawReferer = r.Header.Get("HTTP-Referer")
		sawUA = r.Header.Get("User-Agent")
		switch r.URL.Path {
		case "/key":
			sawKey = r.URL.Path
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"label": "test"}})
		case "/models":
			sawModels = r.URL.Path
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": "openai/gpt-4o-mini", "name": "OpenAI: GPT-4o Mini", "context_length": 128000,
						"pricing": map[string]any{"prompt": "0.00000015", "completion": "0.0000006"}},
					{"id": "anthropic/claude-sonnet-4", "context_length": 200000,
						"pricing": map[string]any{"prompt": "0", "completion": "0"}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(up.Close)
	b := domain.Backend{ID: 3, Name: "or", BaseURL: up.URL, Kind: "openrouter", Token: "Bearer sk-or-test", Enabled: true}
	c := New(staticBackends{b}, up.Client())
	c.CheckOnce()
	st := c.Get(3)
	if !st.Healthy {
		t.Fatalf("unhealthy: %s", st.Error)
	}
	if sawKey != "/key" || sawModels != "/models" || sawAuth != "Bearer sk-or-test" || sawReferer == "" || sawUA == "" {
		t.Fatalf("key %s models %s auth %s referer %s ua %s", sawKey, sawModels, sawAuth, sawReferer, sawUA)
	}
	if len(st.Models) != 2 || st.Models[0] != "openai/gpt-4o-mini" {
		t.Fatalf("models %+v", st.Models)
	}
	if st.Contexts["openai/gpt-4o-mini"] != 128000 || st.Contexts["anthropic/claude-sonnet-4"] != 200000 {
		t.Fatalf("contexts %+v", st.Contexts)
	}
	if st.Providers["openai/gpt-4o-mini"] != "OpenAI" {
		t.Fatalf("provider %+v", st.Providers)
	}
	if !st.Priced["openai/gpt-4o-mini"] || st.Prompt["openai/gpt-4o-mini"] != 0.15 {
		t.Fatalf("price prompt=%v priced=%v", st.Prompt["openai/gpt-4o-mini"], st.Priced)
	}
	cat := c.Catalog([]domain.Backend{b})
	if len(cat) != 2 || cat[0].Provider == "" || !cat[1].Priced {
		t.Fatalf("catalog %+v", cat)
	}
}

func TestProbeOpenComfy(t *testing.T) {
	var sawAuth string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
		case "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": "toy-image", "name": "Toy Image",
						"architecture": map[string]any{"output_modalities": []string{"image"}},
						"pricing":      map[string]any{"image": "0.02"}},
					{"id": "minimax-hailuo-02", "name": "Minimax H3",
						"architecture": map[string]any{"output_modalities": []string{"video"}},
						"pricing":      map[string]any{"image": "0.05"}},
				},
			})
		case "/v1/images/models":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "toy-image"}},
			})
		case "/v1/videos/models":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{
					"id": "minimax-hailuo-02",
					"pricing_skus": map[string]any{"per-video-second": "0.05"},
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(up.Close)
	b := domain.Backend{ID: 11, Name: "comfy", BaseURL: up.URL, Kind: "opencomfy", Token: "sk-test", Enabled: true}
	c := New(staticBackends{b}, up.Client())
	c.CheckOnce()
	st := c.Get(11)
	if !st.Healthy {
		t.Fatalf("unhealthy: %s", st.Error)
	}
	if sawAuth != "Bearer sk-test" {
		t.Fatalf("auth %q", sawAuth)
	}
	if len(st.Models) != 2 {
		t.Fatalf("models %+v", st.Models)
	}
	if !domain.HasMedia(st.Media["toy-image"], domain.MediaImage) {
		t.Fatalf("toy media %+v", st.Media)
	}
	if !domain.HasMedia(st.Media["minimax-hailuo-02"], domain.MediaVideo) {
		t.Fatalf("video media %+v", st.Media)
	}
	if st.Providers["toy-image"] != "OpenComfy" {
		t.Fatalf("provider %+v", st.Providers)
	}
	if st.VideoSec["minimax-hailuo-02"] != 0.05 {
		t.Fatalf("video sec %+v imageusd %+v", st.VideoSec, st.ImageUSD)
	}
	if st.ImageUSD["toy-image"] != 0.02 {
		t.Fatalf("image usd %+v", st.ImageUSD)
	}
	cat := c.Catalog([]domain.Backend{b})
	var video, image bool
	for _, e := range cat {
		if e.Name == "minimax-hailuo-02" && domain.HasMedia(e.Media, domain.MediaVideo) {
			video = true
		}
		if e.Name == "toy-image" && domain.HasMedia(e.Media, domain.MediaImage) {
			image = true
		}
	}
	if !video || !image {
		t.Fatalf("catalog media %+v", cat)
	}
}

func TestProbeOpenComfyBadKey(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(200)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	t.Cleanup(up.Close)
	b := domain.Backend{ID: 13, Name: "comfy", BaseURL: up.URL, Kind: "opencomfy", Token: "sk-wrong", Enabled: true}
	c := New(staticBackends{b}, up.Client())
	c.CheckOnce()
	st := c.Get(13)
	if st.Healthy {
		t.Fatal("health-only must not count as catalog")
	}
	if st.Error == "" || !strings.Contains(st.Error, "модел") {
		t.Fatalf("err %q", st.Error)
	}
}

func TestProbeOpenComfyNeedsKey(t *testing.T) {
	b := domain.Backend{ID: 12, Name: "comfy", BaseURL: "http://127.0.0.1:9", Kind: "opencomfy", Enabled: true}
	c := New(staticBackends{b}, http.DefaultClient)
	c.CheckOnce()
	st := c.Get(12)
	if st.Healthy || !strings.Contains(st.Error, "ключ") {
		t.Fatalf("expected key error, got healthy=%v err=%q", st.Healthy, st.Error)
	}
}

func TestProbeOpenRouterForbidden(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"your IP address is not in the allowlist for this account","code":403}}`))
	}))
	t.Cleanup(up.Close)
	b := domain.Backend{ID: 6, Name: "or", BaseURL: up.URL, Kind: "openrouter", Token: "sk-or-test", Enabled: true}
	c := New(staticBackends{b}, up.Client())
	c.CheckOnce()
	st := c.Get(6)
	if st.Healthy {
		t.Fatal("expected unhealthy")
	}
	if st.Error == "" || st.Error == "403 Forbidden" {
		t.Fatalf("want parsed 403, got %q", st.Error)
	}
}

func TestDecodeImageAndVideoPrices(t *testing.T) {
	img := decodeOpenAICatalog(strings.NewReader(`{"data":[
		{"id":"google/gemini-flash-image","architecture":{"output_modalities":["image"]},
		 "pricing":{"prompt":"0.00000025","completion":"0.0000015","image_output":"0.00003"}},
		{"id":"recraft/recraft-v4","architecture":{"output_modalities":["image"]},
		 "pricing":{"prompt":"0","completion":"0","image_token":"0.04"}}
	]}`))
	if img.ImageTok["google/gemini-flash-image"] < 20 {
		t.Fatalf("gemini img tok %+v", img.ImageTok)
	}
	if img.ImageUSD["recraft/recraft-v4"] != 0.04 {
		t.Fatalf("recraft per image %+v", img.ImageUSD)
	}
	vid := decodeOpenAICatalog(strings.NewReader(`{"data":[
		{"id":"minimax/hailuo-3","pricing_skus":{"duration_seconds":"0.08","duration_seconds_480p":"0.05"}},
		{"id":"bfl/flux-video","pricing_skus":{"cents_per_second_output":"3"}}
	]}`))
	if vid.VideoSec["minimax/hailuo-3"] != 0.08 {
		t.Fatalf("hailuo %+v", vid.VideoSec)
	}
	if vid.VideoSec["bfl/flux-video"] != 0.03 {
		t.Fatalf("cents %+v", vid.VideoSec)
	}
}

func TestMergeDecodedAddsVideo(t *testing.T) {
	a := decodeOpenAICatalog(strings.NewReader(`{"data":[{"id":"openai/gpt-4o-mini"}]}`))
	b := decodeOpenAICatalog(strings.NewReader(`{"data":[{"id":"google/veo-3.1","architecture":{"output_modalities":["video"]}}]}`))
	m := mergeDecoded(a, b)
	if len(m.Names) != 2 {
		t.Fatalf("names %+v", m.Names)
	}
	if !domain.HasMedia(m.Media["google/veo-3.1"], domain.MediaVideo) {
		t.Fatalf("media %+v", m.Media)
	}
}

func TestDecodeAudioMode(t *testing.T) {
	d := decodeOpenAICatalog(strings.NewReader(`{"data":[
		{"id":"gigaam-v3-rnnt","mode":"audio_transcription"},
		{"id":"tts-1","mode":"audio_speech","supported_generation":["speech"]}
	]}`))
	if domain.ExclusiveMedia(d.Media["gigaam-v3-rnnt"]) != domain.MediaTranscribe {
		t.Fatalf("stt %+v", d.Media)
	}
	if domain.ExclusiveMedia(d.Media["tts-1"]) != domain.MediaSpeech {
		t.Fatalf("tts %+v", d.Media)
	}
}

func TestDecodeOpenRouterImageModality(t *testing.T) {
	raw := `{"data":[{"id":"google/gemini-2.5-flash-image","architecture":{"output_modalities":["text","image"]}}]}`
	d := decodeOpenAICatalog(strings.NewReader(raw))
	if !domain.HasMedia(d.Media["google/gemini-2.5-flash-image"], domain.MediaImage) {
		t.Fatalf("%+v", d.Media)
	}
}

func TestProbeDisabledSkipsNetwork(t *testing.T) {
	hits := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(200)
	}))
	t.Cleanup(up.Close)
	b := domain.Backend{ID: 9, Name: "off", BaseURL: up.URL, Kind: "ollama", Enabled: false}
	c := New(staticBackends{b}, up.Client())
	c.CheckOnce()
	st := c.Get(9)
	if st.Healthy || st.Error != "disabled" {
		t.Fatalf("%+v", st)
	}
	if hits != 0 {
		t.Fatalf("probed disabled backend %d times", hits)
	}
	cat := c.Catalog([]domain.Backend{b, {ID: 9, Name: "off", Enabled: false}})
	if len(cat) != 0 {
		t.Fatalf("catalog %+v", cat)
	}
}

func TestProbeOpenRouterNeedsKey(t *testing.T) {
	b := domain.Backend{ID: 4, Name: "or", BaseURL: "http://127.0.0.1:9", Kind: "openrouter", Enabled: true}
	c := New(staticBackends{b}, http.DefaultClient)
	c.CheckOnce()
	st := c.Get(4)
	if st.Healthy || st.Error == "" {
		t.Fatalf("%+v", st)
	}
}

func TestProbeOllamaCloud(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ol-key" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"models": []map[string]any{{"name": "gpt-oss:120b", "size": 0}},
		})
	}))
	t.Cleanup(up.Close)
	b := domain.Backend{ID: 5, Name: "oc", BaseURL: up.URL, Kind: "ollama-cloud", Token: "ol-key", Enabled: true}
	c := New(staticBackends{b}, up.Client())
	c.CheckOnce()
	st := c.Get(5)
	if !st.Healthy {
		t.Fatalf("unhealthy: %s", st.Error)
	}
	if len(st.Models) != 1 || st.Models[0] != "gpt-oss:120b" {
		t.Fatalf("models %+v", st.Models)
	}
	if len(st.Running) != 0 {
		t.Fatalf("cloud must not report local RAM %+v", st.Running)
	}
}

type fakeHubCat struct{ peers []domain.HubPeer }

func (f fakeHubCat) RefreshCatalog() {}
func (f fakeHubCat) Peers() (string, []domain.HubPeer) {
	return "self", f.peers
}

func TestCatalogIncludesHubPeers(t *testing.T) {
	c := New(staticBackends{}, nil)
	c.SetHub(fakeHubCat{peers: []domain.HubPeer{{
		ID: "n1", Name: "ams-1", Online: true,
		Aliases: []domain.HubPeerAlias{{Alias: "google/gemini", Context: 32_000}},
	}}})
	cat := c.Catalog(nil)
	if len(cat) != 1 || cat[0].HubNodeID != "n1" || cat[0].Name != "google/gemini" || !cat[0].HubOnline {
		t.Fatalf("%+v", cat)
	}
}
