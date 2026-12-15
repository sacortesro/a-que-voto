package config

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeSSM answers GetParameter with url for name, and an AWS error for any other name.
func fakeSSM(t *testing.T, name, url string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name           string
			WithDecryption bool
		}
		json.NewDecoder(r.Body).Decode(&in)
		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		if r.Header.Get("X-Amz-Target") != "AmazonSSM.GetParameter" || in.Name != name || !in.WithDecryption {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"__type":"ParameterNotFound"}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"Parameter": map[string]any{"Name": name, "Value": url}})
	}))
	t.Cleanup(srv.Close)
	for k, v := range map[string]string{
		"AWS_ENDPOINT_URL_SSM": srv.URL, "AWS_REGION": "sa-east-1", "AWS_ACCESS_KEY_ID": "test", "AWS_SECRET_ACCESS_KEY": "test",
		"AWS_CONFIG_FILE": "/dev/null", "AWS_SHARED_CREDENTIALS_FILE": "/dev/null",
	} {
		t.Setenv(k, v)
	}
}

func TestDatabaseURL(t *testing.T) {
	const param, secret = "/aqv/preview/db-url", "postgres://from-ssm"
	for _, c := range []struct{ name, url, param, want, wantErr string }{
		{name: "DB_URL wins", url: "postgres://from-env", param: param, want: "postgres://from-env"},
		{name: "from SSM, decrypted", param: param, want: secret},
		{name: "missing parameter names it", param: "/aqv/nope", wantErr: "/aqv/nope"},
		{name: "nothing set", wantErr: "DB_URL"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeSSM(t, param, secret)
			t.Setenv("DB_URL", c.url)
			t.Setenv("DB_URL_PARAMETER", c.param)
			got, err := DatabaseURL(context.Background())
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want one naming %q", err, c.wantErr)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v, want %q", got, err, c.want)
			}
		})
	}
}
