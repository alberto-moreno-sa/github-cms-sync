package enricher

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/alberto-moreno-sa/github-cms-sync/internal/mapper"
)

type fakeOpenAI struct {
	status  int
	answer  string
	request map[string]interface{}
	auth    string
}

func (f *fakeOpenAI) RoundTrip(r *http.Request) (*http.Response, error) {
	f.auth = r.Header.Get("Authorization")
	if err := json.NewDecoder(r.Body).Decode(&f.request); err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: f.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(f.answer))}, nil
}

func write(status int, answer string) (*fakeOpenAI, error) {
	fake := &fakeOpenAI{status: status, answer: answer}
	w := New("key", "some-model")
	w.HTTPClient = &http.Client{Transport: fake}
	_, err := w.Write(context.Background(), mapper.RawProject{Name: "a", ReadmeRaw: strings.Repeat("ñ", maxReadmeChars+50)})
	return fake, err
}

func TestWriteAsksForAStrictObject(t *testing.T) {
	fake, err := write(200, `{"status":"completed","output":[{"type":"reasoning"},{"type":"message","content":[{"type":"output_text","text":"{\"name\":\"A\",\"longDescription\":\"L\"}"}]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if fake.auth != "Bearer key" || fake.request["model"] != "some-model" {
		t.Errorf("auth %q, model %v", fake.auth, fake.request["model"])
	}
	format := fake.request["text"].(map[string]interface{})["format"].(map[string]interface{})
	schema := format["schema"].(map[string]interface{})
	if format["type"] != "json_schema" || format["strict"] != true || schema["additionalProperties"] != false {
		t.Errorf("format %v", format)
	}
	if got, want := len(schema["required"].([]interface{})), len(schema["properties"].(map[string]interface{})); got != want {
		t.Errorf("strict mode needs every property required: %d of %d", got, want)
	}
}

func TestWriteReportsWhatWentWrong(t *testing.T) {
	tests := []struct {
		name, answer, want string
		status             int
	}{
		{"a rejected key", `{"error":{"message":"Incorrect API key"}}`, "401", 401},
		{"a cut answer", `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[]}`, "max_output_tokens", 200},
		{"a refusal", `{"status":"completed","output":[{"type":"message","content":[{"type":"refusal","refusal":"I can't"}]}]}`, "I can't", 200},
		{"no text", `{"status":"completed","output":[]}`, "no text", 200},
		{"empty fields", `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{\"name\":\"\"}"}]}]}`, "empty", 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := write(tt.status, tt.answer); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error about %q", err, tt.want)
			}
		})
	}
}
