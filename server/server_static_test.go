package server

import (
	"embed"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tj/assert"
)

const TestRootPath = "/test-root"

var (
	//go:embed static_test/*
	staticTestData   embed.FS //nolint
	mockServerPrefix ArgoRolloutsServer
	mockServerRoot   ArgoRolloutsServer
)

func init() {
	static = staticTestData
	staticBasePath = "static_test"
	indexHtmlFile = staticBasePath + "/index.html"
	mockServerPrefix = mockArgoRolloutServer(TestRootPath)
	mockServerRoot = mockArgoRolloutServer("/")
}

func TestIndexHtmlIsServed(t *testing.T) {
	tests := []struct {
		server      ArgoRolloutsServer
		requestPath string
	}{
		{mockServerPrefix, TestRootPath + "/"},
		{mockServerPrefix, TestRootPath + "/index.html"},
		{mockServerPrefix, TestRootPath + "/nonsense/../index.html"},
		{mockServerPrefix, TestRootPath + "/test-dir/test.css"},

		{mockServerRoot, "/"},
		{mockServerRoot, "/index.html"},
		{mockServerRoot, "/nonsense/../index.html"},
		{mockServerRoot, "/test-dir/test.css"},
	}
	for _, test := range tests {
		t.Run(test.requestPath, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, test.requestPath, nil)
			w := httptest.NewRecorder()
			test.server.staticFileHttpHandler(w, req)
			res := w.Result()
			defer res.Body.Close()
			data, err := io.ReadAll(res.Body)
			assert.NoError(t, err)
			assert.Equal(t, res.StatusCode, http.StatusOK)
			if strings.HasSuffix(test.requestPath, ".css") {
				assert.Equal(t, res.Header.Get(ContentType), mime.TypeByExtension(".css"))
				assert.Contains(t, string(data), "empty by intent")
			} else {
				assert.Equal(t, res.Header.Get(ContentType), mime.TypeByExtension(".html"))
				assert.Contains(t, string(data), "<title>index-title</title>")
			}
		})
	}
}

func TestWhenFileNotFoundSendIndexPageForUiReactRouter(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, TestRootPath+"/namespace-default", nil)
	w := httptest.NewRecorder()
	mockServerPrefix.staticFileHttpHandler(w, req)
	res := w.Result()
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	assert.NoError(t, err)
	assert.Equal(t, res.StatusCode, http.StatusOK)
	assert.Contains(t, string(data), "<title>index-title</title>")
}

func TestSlashWillBeRedirectedToRootPath(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	mockServerPrefix.staticFileHttpHandler(w, req)
	res := w.Result()
	defer res.Body.Close()
	_, err := io.ReadAll(res.Body)
	assert.NoError(t, err)
	assert.Equal(t, res.StatusCode, http.StatusFound)
	assert.Contains(t, res.Header.Get("Location"), TestRootPath)
}

func TestInvalidFilesOrHackingAttemptReturn404(t *testing.T) {
	tests := []struct {
		requestPath string
	}{
		{"/index.html"}, // should fail, because not prefixed with Option.RootPath
		{"/etc/passwd"},
		{TestRootPath + "/../etc/passwd"},
		{TestRootPath + "/../../etc/passwd"},
		{TestRootPath + "/../../../etc/passwd"},
	}
	for _, test := range tests {
		t.Run(test.requestPath, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, test.requestPath, nil)
			w := httptest.NewRecorder()
			mockServerPrefix.staticFileHttpHandler(w, req)
			res := w.Result()
			defer res.Body.Close()
			assert.Equal(t, res.StatusCode, http.StatusNotFound)
		})
	}
}

func mockArgoRolloutServer(rootPath string) ArgoRolloutsServer {
	s := ArgoRolloutsServer{
		Options: ServerOptions{
			RootPath: rootPath,
		},
	}
	return s
}

const testMainJsBundle = "main.0123456789abcdef0123.js"

func TestIndexHtmlIsNotCached(t *testing.T) {
	tests := []struct {
		server      ArgoRolloutsServer
		requestPath string
	}{
		{mockServerPrefix, TestRootPath},
		{mockServerPrefix, TestRootPath + "/"},
		{mockServerPrefix, TestRootPath + "/index.html"},
		// path based React route, answered with index.html
		{mockServerPrefix, TestRootPath + "/rollouts/default"},
		// a bundle from an older version that no longer exists, answered with index.html
		{mockServerPrefix, TestRootPath + "/main.ffffffffffffffffffff.js"},

		{mockServerRoot, "/"},
		{mockServerRoot, "/index.html"},
		{mockServerRoot, "/main.ffffffffffffffffffff.js"},
	}
	for _, test := range tests {
		t.Run(test.requestPath, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, test.requestPath, nil)
			w := httptest.NewRecorder()
			test.server.staticFileHttpHandler(w, req)
			res := w.Result()
			defer res.Body.Close()
			data, err := io.ReadAll(res.Body)
			assert.NoError(t, err)
			assert.Equal(t, http.StatusOK, res.StatusCode)
			assert.Contains(t, string(data), "<title>index-title</title>")
			assert.Equal(t, "no-cache, private, max-age=0", res.Header.Get(CacheControl))
			assert.Equal(t, "no-cache", res.Header.Get("Pragma"))
			assert.Equal(t, "0", res.Header.Get("X-Accel-Expires"))
			assert.Equal(t, "Thu, 01 Jan 1970 00:00:00 GMT", res.Header.Get("Expires"))
		})
	}
}

func TestMainJsBundleIsCached(t *testing.T) {
	tests := []struct {
		server      ArgoRolloutsServer
		requestPath string
	}{
		{mockServerPrefix, TestRootPath + "/" + testMainJsBundle},
		{mockServerRoot, "/" + testMainJsBundle},
	}
	for _, test := range tests {
		t.Run(test.requestPath, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, test.requestPath, nil)
			w := httptest.NewRecorder()
			test.server.staticFileHttpHandler(w, req)
			res := w.Result()
			defer res.Body.Close()
			data, err := io.ReadAll(res.Body)
			assert.NoError(t, err)
			assert.Equal(t, http.StatusOK, res.StatusCode)
			assert.Contains(t, string(data), "hashed bundle fixture")
			assert.Equal(t, mime.TypeByExtension(".js"), res.Header.Get(ContentType))
			assert.Equal(t, "public, max-age=31536000, immutable", res.Header.Get(CacheControl))
			assert.Empty(t, res.Header.Get("Pragma"))
		})
	}
}

func TestUnhashedAssetsAreNotCached(t *testing.T) {
	// Assets without a content hash in their name (main.css, fonts, images) keep the same
	// name across releases, so they must not be marked as immutable.
	req := httptest.NewRequest(http.MethodGet, TestRootPath+"/test-dir/test.css", nil)
	w := httptest.NewRecorder()
	mockServerPrefix.staticFileHttpHandler(w, req)
	res := w.Result()
	defer res.Body.Close()
	assert.Equal(t, http.StatusOK, res.StatusCode)
	assert.Empty(t, res.Header.Get(CacheControl))
}

func TestIsMainJsBundle(t *testing.T) {
	tests := []struct {
		filePath string
		expected bool
	}{
		{"static/main.32b17f1cfde65fe00500.js", true},
		{"main.32b17f1cfde65fe00500.js", true},
		{"static/main.css", false},
		{"static/main.js", false},
		{"static/main.32b17f1cfde65fe00500.js.map", false},
		{"static/main.32b17f1cfde65fe00500.js.LICENSE.txt", false},
		{"static/main.32b17f1cfde65fe0050.js", false},  // 19 hex characters
		{"static/main.32B17F1CFDE65FE00500.js", false}, // not a webpack hash
		{"static/vendor.32b17f1cfde65fe00500.js", false},
		{"static/index.html", false},
	}
	for _, test := range tests {
		t.Run(test.filePath, func(t *testing.T) {
			assert.Equal(t, test.expected, isMainJsBundle(test.filePath))
		})
	}
}
