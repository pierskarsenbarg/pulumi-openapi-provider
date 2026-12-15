package spec_test

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pierskarsenbarg/pulumi-openapi-provider/pkg/spec"
)

func TestLoad_RejectsNonOpenAPIDocument(t *testing.T) {
	tmp := t.TempDir()
	path := tmp + "/not-openapi.yaml"
	if err := os.WriteFile(path, []byte("foo: bar\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := spec.Load("", path, nil, "")
	if err == nil {
		t.Fatal("expected error for non-OpenAPI document, got nil")
	}
}

func TestLoad_AcceptsSwagger2Document(t *testing.T) {
	swagger2 := []byte(`swagger: "2.0"
info:
  title: Test API
  version: "1.0"
paths: {}
`)
	tmp := t.TempDir()
	path := tmp + "/swagger.yaml"
	if err := os.WriteFile(path, swagger2, 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := spec.Load("", path, nil, "")
	if err != nil {
		t.Fatalf("expected no error for valid Swagger 2.0 spec, got: %v", err)
	}
}

func TestLoad_AcceptsOpenAPI3Document(t *testing.T) {
	oas3 := []byte(`openapi: "3.0.0"
info:
  title: Test API
  version: "1.0"
paths: {}
`)
	tmp := t.TempDir()
	path := tmp + "/oas3.yaml"
	if err := os.WriteFile(path, oas3, 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := spec.Load("", path, nil, "")
	if err != nil {
		t.Fatalf("expected no error for valid OAS3 spec, got: %v", err)
	}
}

var simpleSwaggerSpec = []byte(`swagger: "2.0"
info:
  title: Test API
  version: "1.0"
paths: {}
`)

func TestLoad_URL_UsesNilClientSuccessfully(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(simpleSwaggerSpec)
	}))
	defer srv.Close()

	_, err := spec.Load(srv.URL, "", nil, "")
	if err != nil {
		t.Fatalf("expected no error with nil client, got: %v", err)
	}
}

func TestLoad_URL_NilClientTimesOut(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer srv.Close()
	defer close(release)

	orig := spec.DefaultHTTPClient.Timeout
	spec.DefaultHTTPClient.Timeout = 50 * time.Millisecond
	defer func() { spec.DefaultHTTPClient.Timeout = orig }()

	_, err := spec.Load(srv.URL, "", nil, "")
	if err == nil || !strings.Contains(err.Error(), "Client.Timeout") {
		t.Fatalf("expected client timeout error, got: %v", err)
	}
}

func TestLoad_URL_UsesProvidedClient(t *testing.T) {
	requested := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = true
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(simpleSwaggerSpec)
	}))
	defer srv.Close()

	seen := false
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			seen = true
			return http.DefaultTransport.RoundTrip(r)
		}),
	}

	_, err := spec.Load(srv.URL, "", client, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !requested {
		t.Fatal("test server was never called")
	}
	if !seen {
		t.Fatal("custom transport was not used")
	}
}

func TestLoad_URL_PropagatesClientError(t *testing.T) {
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Err: fmt.Errorf("connection refused")}
		}),
	}

	_, err := spec.Load("http://127.0.0.1:1/openapi.yaml", "", client, "")
	if err == nil {
		t.Fatal("expected error from failing client, got nil")
	}
}

func TestLoad_URL_SetsUserAgent(t *testing.T) {
	var gotUserAgent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUserAgent = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(simpleSwaggerSpec)
	}))
	defer srv.Close()

	_, err := spec.Load(srv.URL, "", nil, "my-provider/1.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotUserAgent != "my-provider/1.0" {
		t.Errorf("User-Agent = %q, want my-provider/1.0", gotUserAgent)
	}
}

func TestLoad_URL_NoUserAgentWhenEmpty(t *testing.T) {
	var gotUserAgent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUserAgent = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(simpleSwaggerSpec)
	}))
	defer srv.Close()

	_, err := spec.Load(srv.URL, "", nil, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotUserAgent != "" && !strings.HasPrefix(gotUserAgent, "Go-http-client/") {
		t.Errorf("User-Agent = %q, want empty or Go's default client UA", gotUserAgent)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLoad_URL_RejectsNonSuccessStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "<html>not found</html>", http.StatusNotFound)
	}))
	defer srv.Close()

	_, err := spec.Load(srv.URL, "", nil, "")
	if err == nil || !strings.Contains(err.Error(), "HTTP 404") || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected HTTP 404 error with body, got: %v", err)
	}
}

func TestLoad_URL_RejectsOversizedSpec(t *testing.T) {
	spec.SetMaxSpecBytes(t, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(simpleSwaggerSpec)
	}))
	defer srv.Close()

	_, err := spec.Load(srv.URL, "", nil, "")
	if err == nil || !strings.Contains(err.Error(), "exceeds 16 byte limit") {
		t.Fatalf("expected size limit error, got: %v", err)
	}
}
