package repolist

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alberto-moreno-sa/github-cms-sync/internal/contentful"
	"github.com/alberto-moreno-sa/go-service-kit/github"
)

func ptr(s string) *string { return &s }

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func noReadme(string) string { return "" }

func names(list []contentful.Repository) []string {
	out := make([]string, len(list))
	for i, r := range list {
		out[i] = r.Name
	}
	return out
}

func TestBuildOrdersByLatestPushAndStartsUnselected(t *testing.T) {
	repos := []github.Repo{
		{Name: "old", PushedAt: day("2017-03-28"), Description: ptr("Old game")},
		{Name: "newest", PushedAt: day("2026-12-28"), Description: ptr("New site")},
		{Name: "middle", PushedAt: day("2026-02-15"), Description: ptr("A service")},
	}

	got := Build(repos, nil, nil, noReadme)

	want := []contentful.Repository{
		{Name: "newest", Selected: false, Description: "New site", UpdatedAt: "2026-12-28"},
		{Name: "middle", Selected: false, Description: "A service", UpdatedAt: "2026-02-15"},
		{Name: "old", Selected: false, Description: "Old game", UpdatedAt: "2017-03-28"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestBuildKeepsWhatWasEditedByHand(t *testing.T) {
	repos := []github.Repo{
		{Name: "a", PushedAt: day("2026-01-02"), Description: ptr("From GitHub")},
		{Name: "b", PushedAt: day("2026-01-01"), Description: ptr("Also GitHub")},
	}
	current := []contentful.Repository{
		{Name: "a", Selected: true, Order: 3, Description: "My own words", UpdatedAt: "2025-01-01"},
	}

	got := Build(repos, current, map[string]string{"a": "From the site"}, noReadme)

	if !got[0].Selected || got[0].Description != "My own words" {
		t.Errorf("a lost its edits: %+v", got[0])
	}
	if got[0].UpdatedAt != "2026-01-02" {
		t.Errorf("a should carry the new push date, got %s", got[0].UpdatedAt)
	}
	if got[0].Order != 3 {
		t.Errorf("a lost its place on the site, got order %d", got[0].Order)
	}
	if got[1].Selected || got[1].Order != 0 {
		t.Errorf("b is new and must start unselected and without a place: %+v", got[1])
	}
}

func TestBuildDropsRepositoriesNoLongerOffered(t *testing.T) {
	current := []contentful.Repository{{Name: "archived-since", Selected: true}, {Name: "a"}}

	got := Build([]github.Repo{{Name: "a"}}, current, nil, noReadme)

	if !reflect.DeepEqual(names(got), []string{"a"}) {
		t.Fatalf("got %v", names(got))
	}
	if lost := LostSelections(current, got); !reflect.DeepEqual(lost, []string{"archived-since"}) {
		t.Errorf("a selected repository left the list unreported: %v", lost)
	}
}

func TestDescriptionSources(t *testing.T) {
	readme := func(string) string { return "# Title\n\nWhat the README says.\n" }
	tests := []struct {
		name string
		repo github.Repo
		site map[string]string
		want string
	}{
		{"the site's summary comes first", github.Repo{Name: "x", Description: ptr("GitHub")}, map[string]string{"x": "Site"}, "Site"},
		{"then GitHub's description", github.Repo{Name: "x", Description: ptr(" GitHub ")}, nil, "GitHub"},
		{"a description that only repeats the name explains nothing", github.Repo{Name: "go-service-kit", Description: ptr("go-service-kit")}, nil, "What the README says."},
		{"then the README", github.Repo{Name: "x"}, nil, "What the README says."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build([]github.Repo{tt.repo}, nil, tt.site, readme)
			if got[0].Description != tt.want {
				t.Errorf("got %q, want %q", got[0].Description, tt.want)
			}
		})
	}
}

func TestReadmeIsOnlyReadWhenNothingElseExplainsTheRepo(t *testing.T) {
	asked := []string{}
	readme := func(name string) string { asked = append(asked, name); return "" }

	Build([]github.Repo{{Name: "described", Description: ptr("Yes")}, {Name: "bare"}}, nil, nil, readme)

	if !reflect.DeepEqual(asked, []string{"bare"}) {
		t.Errorf("asked for %v", asked)
	}
}

func TestFirstParagraph(t *testing.T) {
	tests := []struct{ name, md, want string }{
		{"skips title, badges and html", "<p align=\"center\">\n# App\n[![CI](https://x/b.svg)](https://x)\n![shot](a.png)\n\nA tool that\ndoes things.\n\nMore.", "A tool that does things."},
		{"skips code blocks", "```bash\nnpm install\n```\n\nReal text.", "Real text."},
		{"reads links and emphasis as plain text", "Uses **Go** and [Contentful](https://c.com) with `cobra`.", "Uses Go and Contentful with cobra."},
		{"nothing to say", "# Only a title\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := firstParagraph(tt.md); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}

	long := firstParagraph(strings.Repeat("palabra ", 80))
	if n := len([]rune(long)); n > maxDescription || !strings.HasSuffix(long, "palabra…") {
		t.Errorf("long text must be cut at a word within %d runes, got %d: %q", maxDescription, n, long)
	}
}

func TestChosenTakesOnlyTheNumberedOnesInTheirOrder(t *testing.T) {
	list := []contentful.Repository{
		{Name: "second", Selected: true, Order: 2},
		{Name: "off", Selected: false, Order: 0},
		{Name: "first", Selected: true, Order: 1},
		{Name: "tenth", Selected: true, Order: 10},
	}

	chosen, ignored := Chosen(list)

	if want := []string{"first", "second", "tenth"}; !reflect.DeepEqual(names(chosen), want) {
		t.Errorf("got %v, want %v", names(chosen), want)
	}
	if len(ignored) != 0 {
		t.Errorf("nothing here is half marked, got %v", ignored)
	}
}

func TestChosenReportsTheHalfMarkedOnes(t *testing.T) {
	list := []contentful.Repository{
		{Name: "selected without a number", Selected: true, Order: 0},
		{Name: "numbered but off", Selected: false, Order: 3},
		{Name: "negative", Selected: true, Order: -1},
		{Name: "ok", Selected: true, Order: 1},
	}

	chosen, ignored := Chosen(list)

	if !reflect.DeepEqual(names(chosen), []string{"ok"}) {
		t.Errorf("got %v", names(chosen))
	}
	if want := []string{"selected without a number", "numbered but off", "negative"}; !reflect.DeepEqual(ignored, want) {
		t.Errorf("got %v, want %v", ignored, want)
	}
}

func TestChosenBreaksATieByTheLatestPush(t *testing.T) {
	chosen, _ := Chosen([]contentful.Repository{
		{Name: "newer", Selected: true, Order: 1},
		{Name: "older", Selected: true, Order: 1},
	})
	if want := []string{"newer", "older"}; !reflect.DeepEqual(names(chosen), want) {
		t.Errorf("got %v, want %v", names(chosen), want)
	}
}
