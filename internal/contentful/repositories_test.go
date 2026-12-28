package contentful

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeCMA struct {
	respond func(*http.Request) (int, string)
	calls   []string
	bodies  []string
	headers []http.Header
}

func (f *fakeCMA) RoundTrip(r *http.Request) (*http.Response, error) {
	body := ""
	if r.Body != nil {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		body = string(b)
	}
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	f.bodies = append(f.bodies, body)
	f.headers = append(f.headers, r.Header)
	status, resp := f.respond(r)
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(resp)), Header: http.Header{}}, nil
}

func clientWith(status int, body string) (*Client, *fakeCMA) {
	fake := &fakeCMA{respond: func(*http.Request) (int, string) { return status, body }}
	c := NewClient("space", "token")
	c.HTTPClient = &http.Client{Transport: fake}
	return c, fake
}

func TestGetRepositories(t *testing.T) {
	c, fake := clientWith(200, `{"total":1,"items":[{"sys":{"id":"e1","version":4},"fields":{"repositories":{"en-US":[{"name":"a","selected":true,"description":"d","updatedAt":"2026-01-01"}]}}}]}`)

	got, err := c.GetRepositories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.EntryID != "e1" || got.Version != 4 || len(got.Repositories) != 1 || !got.Repositories[0].Selected {
		t.Errorf("got %+v", got)
	}
	if fake.calls[0] != "GET /spaces/space/environments/master/entries" {
		t.Errorf("called %s", fake.calls[0])
	}
}

func TestGetRepositoriesBeforeTheEntryExists(t *testing.T) {
	c, _ := clientWith(200, `{"total":0,"items":[]}`)

	got, err := c.GetRepositories(context.Background())
	if err != nil || got.EntryID != "" || len(got.Repositories) != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestGetRepositoriesRefusesToGuess(t *testing.T) {
	tests := []struct{ name, body string }{
		{"two entries", `{"total":2,"items":[{"sys":{"id":"e1"}},{"sys":{"id":"e2"}}]}`},
		{"a flag typed as text", `{"total":1,"items":[{"sys":{"id":"e1"},"fields":{"repositories":{"en-US":[{"name":"a","selected":"true"}]}}}]}`},
		{"an order typed as text", `{"total":1,"items":[{"sys":{"id":"e1"},"fields":{"repositories":{"en-US":[{"name":"a","order":"1"}]}}}]}`},
		{"not a list", `{"total":1,"items":[{"sys":{"id":"e1"},"fields":{"repositories":{"en-US":{"a":true}}}}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := clientWith(200, tt.body)
			if _, err := c.GetRepositories(context.Background()); err == nil {
				t.Error("expected an error: saving over this would lose the selection")
			}
		})
	}
}

func TestSaveRepositoriesCreatesTheEntryOnce(t *testing.T) {
	c, fake := clientWith(201, `{"sys":{"id":"new","version":1}}`)

	id, err := c.SaveRepositories(context.Background(), &RepositoriesResult{}, []Repository{{Name: "a"}})
	if err != nil || id != "new" {
		t.Fatalf("got %q, %v", id, err)
	}
	if fake.calls[0] != "POST /spaces/space/environments/master/entries" || fake.headers[0].Get("X-Contentful-Content-Type") != "repositories" {
		t.Errorf("called %s with %v", fake.calls[0], fake.headers[0])
	}
	if !strings.Contains(fake.bodies[0], `"selected":false,"order":0`) {
		t.Errorf("the flag and the order must be written out so they can be edited: %s", fake.bodies[0])
	}
}

func TestSaveRepositoriesUpdatesUnderTheVersionItRead(t *testing.T) {
	c, fake := clientWith(200, `{"sys":{"id":"e1","version":5}}`)
	read := &RepositoriesResult{EntryID: "e1", Version: 4, RawFields: map[string]interface{}{"other": map[string]interface{}{"en-US": "kept"}}}

	if _, err := c.SaveRepositories(context.Background(), read, []Repository{{Name: "a"}}); err != nil {
		t.Fatal(err)
	}
	if fake.calls[0] != "PUT /spaces/space/environments/master/entries/e1" || fake.headers[0].Get("X-Contentful-Version") != "4" {
		t.Errorf("called %s, version %s", fake.calls[0], fake.headers[0].Get("X-Contentful-Version"))
	}
	var sent struct {
		Fields map[string]map[string]interface{} `json:"fields"`
	}
	if err := json.Unmarshal([]byte(fake.bodies[0]), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Fields["other"]["en-US"] != "kept" {
		t.Errorf("an unrelated field was dropped: %s", fake.bodies[0])
	}
}

func TestSaveRepositoriesReportsARejectedToken(t *testing.T) {
	c, _ := clientWith(401, `{"message":"The access token you sent could not be found or is invalid."}`)
	if _, err := c.SaveRepositories(context.Background(), &RepositoriesResult{}, nil); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("got %v", err)
	}
}
