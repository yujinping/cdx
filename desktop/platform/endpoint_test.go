package platform

import "testing"

func TestFromEnvParsesURL(t *testing.T) {
	env := map[string]string{"CDX_URL": "http://127.0.0.1:4123/?token=abc123"}
	ep, ok := FromEnv(mapGetenv(env))
	if !ok {
		t.Fatal("FromEnv should accept CDX_URL")
	}
	if ep.Base != "http://127.0.0.1:4123" || ep.Token != "abc123" || ep.Port != 4123 {
		t.Fatalf("endpoint = %+v", ep)
	}
	if got, want := ep.URL(), "http://127.0.0.1:4123/?token=abc123"; got != want {
		t.Fatalf("URL() = %q, want %q", got, want)
	}
}

func TestFromEnvParsesBaseAndToken(t *testing.T) {
	env := map[string]string{"CDX_BASE": "127.0.0.1:5000", "CDX_TOKEN": "tok"}
	ep, ok := FromEnv(mapGetenv(env))
	if !ok {
		t.Fatal("FromEnv should accept CDX_BASE+CDX_TOKEN")
	}
	if ep.Base != "http://127.0.0.1:5000" || ep.Token != "tok" || ep.Port != 5000 {
		t.Fatalf("endpoint = %+v", ep)
	}
	if got, want := ep.URL(), "http://127.0.0.1:5000/?token=tok"; got != want {
		t.Fatalf("URL() = %q, want %q", got, want)
	}
}

func TestFromEnvAbsent(t *testing.T) {
	if _, ok := FromEnv(mapGetenv(map[string]string{})); ok {
		t.Fatal("FromEnv should report false with no override")
	}
	if _, ok := FromEnv(nil); ok {
		t.Fatal("FromEnv(nil) should report false")
	}
}

func TestEndpointURLEscapesToken(t *testing.T) {
	ep := Endpoint{Base: "http://127.0.0.1:1/", Token: "a b"}
	if got, want := ep.URL(), "http://127.0.0.1:1/?token=a+b"; got != want {
		t.Fatalf("URL() = %q, want %q", got, want)
	}
}
