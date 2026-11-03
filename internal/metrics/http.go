package metrics

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// HTTP counts every request. Routes with ids collapse to a template so a
// video id cannot create a new series.
func HTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		httpInflight.Inc()
		defer httpInflight.Dec()
		capw := &capture{ResponseWriter: w}
		next.ServeHTTP(capw, r)
		route := Route(r.URL.Path)
		method := r.Method
		if method == "" {
			method = "GET"
		}
		status := capw.status
		if status == 0 {
			status = http.StatusOK
		}
		httpRequests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
		httpDuration.WithLabelValues(method, route).Observe(time.Since(start).Seconds())
		if capw.n > 0 {
			httpResponseBytes.WithLabelValues(method, route).Add(float64(capw.n))
		}
		if r.ContentLength > 0 {
			httpRequestBytes.WithLabelValues(method, route).Add(float64(r.ContentLength))
		}
	})
}

// Route collapses a path to a low-cardinality label.
func Route(p string) string {
	switch p {
	case "/health", "/ready", "/metrics", "/openapi.json", "/docs",
		"/v1/chat/completions", "/v1/embeddings", "/v1/systemone",
		"/v1/images/generations", "/v1/videos", "/v1/models", "/v1/model/info",
		"/model/info", "/api/chat", "/api/embed", "/api/tags", "/mcp", "/":
		return p
	}
	switch {
	case strings.HasPrefix(p, "/v1/images/"):
		return "/v1/images/{id}"
	case strings.HasPrefix(p, "/v1/videos/") && strings.HasSuffix(p, "/content"):
		return "/v1/videos/{id}/content"
	case strings.HasPrefix(p, "/v1/videos/"):
		return "/v1/videos/{id}"
	case strings.HasPrefix(p, "/admin/videos/") && strings.HasSuffix(p, "/content"):
		return "/admin/videos/{id}/content"
	case strings.HasPrefix(p, "/admin/videos/"):
		return "/admin/videos/{id}"
	case strings.HasPrefix(p, "/admin/images/") && p != "/admin/images":
		return "/admin/images/{id}"
	case p == "/admin" || p == "/admin/login":
		return p
	case strings.HasPrefix(p, "/admin/"):
		rest := strings.TrimPrefix(p, "/admin/")
		seg, _, _ := strings.Cut(rest, "/")
		if seg == "" || strings.Contains(seg, "..") {
			return "/admin"
		}
		return "/admin/" + seg
	case strings.HasPrefix(p, "/mcp/"):
		return "/mcp/{name}"
	case p == "/a2a/connect" || p == "/a2a/directory" || p == "/a2a/messages" || p == "/a2a/register":
		return p
	case strings.HasPrefix(p, "/a2a/"):
		return "/a2a/{name}"
	case strings.HasPrefix(p, "/.well-known/"):
		return "/.well-known"
	default:
		return "other"
	}
}

type capture struct {
	http.ResponseWriter
	status int
	n      int
}

func (c *capture) WriteHeader(code int) {
	if c.status == 0 {
		c.status = code
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *capture) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	n, err := c.ResponseWriter.Write(b)
	c.n += n
	return n, err
}

func (c *capture) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (c *capture) Unwrap() http.ResponseWriter { return c.ResponseWriter }
