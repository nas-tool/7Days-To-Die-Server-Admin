package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/config"
)

func TestOriginAllowed_WhenBehindProxy_ExpectForwardedHost(t *testing.T) {
	server := &Server{deps: Deps{Config: &config.Config{TrustProxy: true}}}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	request.Host = "127.0.0.1:7777"
	request.Header.Set("X-Forwarded-Host", "127.0.0.1:7777, localhost:3000")
	if !server.originAllowed(request, "localhost:3000") {
		t.Fatal("代理后的原始 Host 应通过校验")
	}
	if server.originAllowed(request, "evil.example.com") {
		t.Fatal("非本站点来源不应通过校验")
	}
}

func TestOriginAllowed_WhenTrustProxyDisabled_ExpectForwardedHostIgnored(t *testing.T) {
	server := &Server{deps: Deps{Config: &config.Config{}}}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	request.Host = "127.0.0.1:7777"
	request.Header.Set("X-Forwarded-Host", "localhost:3000")
	if server.originAllowed(request, "localhost:3000") {
		t.Fatal("未开启 trustProxy 时不应信任转发头")
	}
	if !server.originAllowed(request, "127.0.0.1:7777") {
		t.Fatal("直连 Host 应通过校验")
	}
}

func TestIsStaticAsset(t *testing.T) {
	cases := map[string]bool{
		"/_next/static/chunks/app/config/page-11f11cbe05807003.js": true,
		"/_next/static/css/abc.css":                                true,
		"/dashboard/index.txt":                                     true,
		"/favicon.ico":                                             true,
		"/assets/logo.svg":                                         true,
		"/api/v1/meta":                                             false,
		"/api/v1/logs/history":                                     false,
		"/dashboard/":                                              false,
		"/login":                                                   false,
		"/":                                                        false,
	}
	for requestPath, expected := range cases {
		if actual := isStaticAsset(requestPath); actual != expected {
			t.Fatalf("%s 期望 %v，实际 %v", requestPath, expected, actual)
		}
	}
}
