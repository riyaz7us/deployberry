package webservers

import (
	"strings"
	"testing"
)

func TestValidateRejectsUnsafeValues(t *testing.T) {
	valid := WebConfig{Domain: "app.example.com", RootPath: "/opt/apps/app", ReverseProxyURL: "http://127.0.0.1:9000"}
	if err := valid.validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	cases := map[string]WebConfig{
		"path traversal in domain": {Domain: "../../etc/passwd", RootPath: "/x"},
		"empty domain":             {Domain: "", RootPath: "/x"},
		"domain without tld":       {Domain: "localhost", RootPath: "/x"},
		"directive in proxy URL":   {Domain: "a.com", RootPath: "/x", ReverseProxyURL: "http://x }\n:80 {\nrespond hi"},
		"space in root path":       {Domain: "a.com", RootPath: "/x import /etc/passwd"},
		"comment in proxy URL":     {Domain: "a.com", RootPath: "/x", ReverseProxyURL: "http://x#"},
		"brace in root path":       {Domain: "a.com", RootPath: "/x{"},
	}
	for name, cfg := range cases {
		if err := cfg.validate(); err == nil {
			t.Errorf("%s: accepted %+v", name, cfg)
		}
	}
}

func TestGenerateCaddyConfig(t *testing.T) {
	out, err := GenerateCaddyConfig(WebConfig{
		Domain:          "app.example.com",
		RootPath:        "/opt/apps/app",
		ReverseProxyURL: "http://127.0.0.1:9000",
		EnableGzip:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"app.example.com {", "reverse_proxy http://127.0.0.1:9000", "encode gzip"} {
		if !strings.Contains(out, want) {
			t.Errorf("config is missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "php_fastcgi") {
		t.Errorf("config still contains PHP:\n%s", out)
	}
}
