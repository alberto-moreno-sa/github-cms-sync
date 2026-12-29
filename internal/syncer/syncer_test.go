package syncer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/alberto-moreno-sa/github-cms-sync/internal/config"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/contentful"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/enricher"
	githubapi "github.com/alberto-moreno-sa/go-service-kit/github"
)

const onSite = `[
 {"name":"Old","slug":"old","shortDescription":"s","longDescription":"l","technologies":[],"highlights":[],"featured":true},
 {"name":"Bee","slug":"b","shortDescription":"site text","longDescription":"long b","technologies":["Go"],"highlights":["h"],"featured":false,"liveUrl":"https://b.example","imageUrl":"https://b.example/i.png","category":"Web"}
]`

// services stands in for GitHub, Contentful and OpenAI at once.
type services struct {
	list  string
	calls []string
	saved string
}

func (s *services) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		var err error
		if body, err = io.ReadAll(r.Body); err != nil {
			return nil, err
		}
	}
	s.calls = append(s.calls, r.Method+" "+r.URL.Host+r.URL.Path)
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(s.answer(r, string(body))))}, nil
}

func (s *services) answer(r *http.Request, body string) string {
	path := r.URL.Path
	switch {
	case r.URL.Host == "api.openai.com":
		text, err := json.Marshal(`{"name":"Ay","shortDescription":"ai short","longDescription":"ai long","technologies":["Go"],"highlights":["x"],"category":"Backend","gradient":"from-cyan-500 to-blue-600"}`)
		if err != nil {
			panic(err)
		}
		return fmt.Sprintf(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":%s}]}]}`, text)
	case strings.HasSuffix(path, "/repos"):
		return `[{"name":"a","html_url":"https://github.com/me/a","homepage":"https://a.example","pushed_at":"2026-01-01T00:00:00Z"},{"name":"b","html_url":"https://github.com/me/b","pushed_at":"2025-01-01T00:00:00Z"}]`
	case strings.HasSuffix(path, "/languages"):
		return `{"Go":10}`
	case strings.HasSuffix(path, "/readme"):
		return `{"content":"","encoding":"base64"}`
	case r.Method == http.MethodPut && strings.HasSuffix(path, "/published"):
		return `{}`
	case r.Method == http.MethodPut:
		s.saved = body
		return `{"sys":{"id":"projects","version":8}}`
	case strings.HasSuffix(path, "/entries"):
		return fmt.Sprintf(`{"total":1,"items":[{"sys":{"id":"list","version":1},"fields":{"repositories":{"en-US":%s}}}]}`, s.list)
	default:
		return fmt.Sprintf(`{"sys":{"id":"projects","version":7},"fields":{"title":{"en-US":"Projects"},"content":{"en-US":%s}}}`, onSite)
	}
}

func (s *services) called(prefix string) int {
	n := 0
	for _, c := range s.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func syncerWith(list string, cfg config.Config) (*Syncer, *services) {
	fake := &services{list: list}
	http := &http.Client{Transport: fake}
	cfg.GitHubUsername, cfg.EntryID, cfg.MaxFeatured = "me", "projects", 1
	gh := githubapi.NewClient("")
	gh.HTTPClient = http
	cma := contentful.NewClient("space", "token")
	cma.HTTPClient = http
	writer := enricher.New(cfg.OpenAIAPIKey, "model")
	writer.HTTPClient = http
	return New(&cfg, gh, cma, writer), fake
}

func slugs(projects []contentful.Project) []string {
	out := make([]string, len(projects))
	for i, p := range projects {
		out[i] = p.Slug
	}
	return out
}

func TestPlanShowsTheNumberedOnesAndSavesNothing(t *testing.T) {
	s, fake := syncerWith(`[{"name":"a","selected":true,"order":2,"description":""},{"name":"b","selected":true,"order":1,"description":"my words"},{"name":"z","selected":true,"order":0}]`, config.Config{OpenAIAPIKey: "key"})

	plan, err := s.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := slugs(plan.Projects); !reflect.DeepEqual(got, []string{"b", "a"}) {
		t.Fatalf("got %v", got)
	}
	if !reflect.DeepEqual(plan.Written, []string{"a"}) || !reflect.DeepEqual(plan.Removed, []string{"old"}) || !reflect.DeepEqual(plan.Ignored, []string{"z"}) {
		t.Errorf("written %v, removed %v, ignored %v", plan.Written, plan.Removed, plan.Ignored)
	}

	b, a := plan.Projects[0], plan.Projects[1]
	if b.LongDescription != "long b" || b.LiveURL != "https://b.example" || b.ImageURL != "https://b.example/i.png" {
		t.Errorf("what the site had was lost: %+v", b)
	}
	if b.ShortDescription != "site text" {
		t.Errorf("the list only explains the repository, its text is not the site's: got %q", b.ShortDescription)
	}
	if a.LongDescription != "ai long" || a.ShortDescription != "ai short" || a.GithubURL != "https://github.com/me/a" || a.LiveURL != "https://a.example" {
		t.Errorf("new project: %+v", a)
	}
	if !b.Featured || a.Featured {
		t.Errorf("featured must follow the order: b %v, a %v", b.Featured, a.Featured)
	}
	if n := fake.called("PUT"); n != 0 {
		t.Errorf("planning saved something: %v", fake.calls)
	}
}

func TestPlanNeedsNoOpenAIWhenTheSiteHasEveryText(t *testing.T) {
	s, fake := syncerWith(`[{"name":"b","selected":true,"order":1}]`, config.Config{})
	if _, err := s.Plan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fake.called("POST api.openai.com") != 0 || fake.called("GET api.github.com") != 0 {
		t.Errorf("unneeded calls: %v", fake.calls)
	}
}

func TestPlanRewritesEveryTextWhenForced(t *testing.T) {
	s, _ := syncerWith(`[{"name":"b","selected":true,"order":1,"description":"list"}]`, config.Config{OpenAIAPIKey: "key", ForceUpdate: true})
	plan, err := s.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b := plan.Projects[0]
	if !reflect.DeepEqual(plan.Written, []string{"b"}) || b.LongDescription != "ai long" || b.ShortDescription != "ai short" {
		t.Errorf("written %v: %+v", plan.Written, b)
	}
	if b.LiveURL != "https://b.example" || b.ImageURL != "https://b.example/i.png" {
		t.Errorf("the links set by hand were lost: %+v", b)
	}
}

func TestPlanFromPublishesWhatWasReviewed(t *testing.T) {
	s, fake := syncerWith(`[]`, config.Config{ForceUpdate: true})
	reviewed := []contentful.Project{{Slug: "b", LongDescription: "as reviewed"}, {Slug: "a"}}

	plan, err := s.PlanFrom(context.Background(), reviewed)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Projects, reviewed) || !reflect.DeepEqual(plan.Added, []string{"a"}) || !reflect.DeepEqual(plan.Removed, []string{"old"}) {
		t.Errorf("got %+v", plan)
	}
	if _, err := s.Publish(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	if fake.called("POST api.openai.com") != 0 || !strings.Contains(fake.saved, "as reviewed") {
		t.Errorf("the reviewed texts must be published as they are: %v, %s", fake.calls, fake.saved)
	}
	if _, err := s.PlanFrom(context.Background(), nil); err == nil {
		t.Error("an empty file must not empty the site")
	}
}

func TestPlanFromRewritesOnlyTheNamedOnes(t *testing.T) {
	s, fake := syncerWith(`[]`, config.Config{OpenAIAPIKey: "key"})
	reviewed := []contentful.Project{
		{Slug: "a", LongDescription: "as reviewed", Featured: true},
		{Slug: "b", LongDescription: "outdated", LiveURL: "https://kept.example", Featured: true},
	}

	plan, err := s.PlanFrom(context.Background(), reviewed, "b")
	if err != nil {
		t.Fatal(err)
	}
	a, b := plan.Projects[0], plan.Projects[1]
	if !reflect.DeepEqual(a, reviewed[0]) {
		t.Errorf("a was not named and changed: %+v", a)
	}
	if b.LongDescription != "ai long" || b.Slug != "b" || b.LiveURL != "https://kept.example" || !b.Featured {
		t.Errorf("b: %+v", b)
	}
	if !reflect.DeepEqual(plan.Written, []string{"b"}) || fake.called("POST api.openai.com") != 1 {
		t.Errorf("written %v, calls %v", plan.Written, fake.calls)
	}
	if reviewed[1].LongDescription != "outdated" {
		t.Error("the reviewed projects were changed in place")
	}
	if _, err := s.PlanFrom(context.Background(), reviewed, "typo"); err == nil || !strings.Contains(err.Error(), "typo") {
		t.Errorf("a name that is not there must be reported, got %v", err)
	}
}

func TestPlanRewritesOnlyTheNamedOnes(t *testing.T) {
	s, _ := syncerWith(`[{"name":"b","selected":true,"order":1}]`, config.Config{OpenAIAPIKey: "key"})
	plan, err := s.Plan(context.Background(), "b")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Projects[0].LongDescription != "ai long" {
		t.Errorf("got %+v", plan.Projects[0])
	}
}

func TestPlanStopsBeforeEmptyingTheSite(t *testing.T) {
	tests := []struct {
		name, list, want string
		cfg              config.Config
	}{
		{"nothing is numbered", `[{"name":"b","selected":true,"order":0}]`, "no repository", config.Config{OpenAIAPIKey: "key"}},
		{"a new repository and no key", `[{"name":"a","selected":true,"order":1}]`, "OPENAI_API_KEY", config.Config{}},
		{"a repository GitHub does not show", `[{"name":"gone","selected":true,"order":1}]`, "gone", config.Config{OpenAIAPIKey: "key"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := syncerWith(tt.list, tt.cfg)
			if _, err := s.Plan(context.Background()); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error about %q", err, tt.want)
			}
		})
	}
}

func TestChangedTellsWhetherThereIsAnythingToPublish(t *testing.T) {
	s, _ := syncerWith(`[{"name":"b","selected":true,"order":1}]`, config.Config{})
	plan, err := s.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Changed() {
		t.Error("old leaves the site, that is a change")
	}
	same, err := s.PlanFrom(context.Background(), plan.read.Projects)
	if err != nil {
		t.Fatal(err)
	}
	if same.Changed() {
		t.Error("the site already shows exactly this")
	}
}

func TestPublishSavesThePlanAndPublishesIt(t *testing.T) {
	s, fake := syncerWith(`[{"name":"b","selected":true,"order":1}]`, config.Config{})
	plan, err := s.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stats, err := s.Publish(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total != 1 || stats.NewAdded != 0 {
		t.Errorf("got %+v", stats)
	}
	if !strings.Contains(fake.saved, `"liveUrl":"https://b.example"`) || !strings.Contains(fake.saved, `"title":{"en-US":"Projects"}`) || strings.Contains(fake.saved, `"slug":"old"`) {
		t.Errorf("saved %s", fake.saved)
	}
	if fake.called("PUT api.contentful.com/spaces/space/environments/master/entries/projects/published") != 1 {
		t.Errorf("not published: %v", fake.calls)
	}
}
