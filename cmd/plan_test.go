package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alberto-moreno-sa/github-cms-sync/internal/contentful"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/syncer"
)

var plan = &syncer.Plan{
	Projects: []contentful.Project{{
		Name: "Bee", Slug: "b", ShortDescription: "short", LongDescription: "long", GithubURL: "https://github.com/me/b",
		LiveURL: "https://b.example", Technologies: []string{"Go", "SQL"}, Highlights: []string{"fast"}, Featured: true, Category: "Backend",
	}},
	Written: []string{"b"},
	Removed: []string{"old"},
}

func TestDescribeShowsEveryText(t *testing.T) {
	got := describe(plan)
	for _, want := range []string{"### 1. Bee (Featured, Backend)", "**Short:** short", "**Long:** long", "**Technologies:** Go, SQL", "- fast", "https://b.example", "Written by OpenAI: b", "Leaving the site: old"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "New on the site") {
		t.Errorf("nothing is new here:\n%s", got)
	}
}

func TestSavePlanKeepsTheProjectsAsTheyAre(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan.json")
	if err := savePlan(path, plan); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []contentful.Project
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, plan.Projects) {
		t.Errorf("got %+v", got)
	}
}
