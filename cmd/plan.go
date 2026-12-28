package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/alberto-moreno-sa/github-cms-sync/internal/contentful"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/syncer"
)

// makePlan works the plan out, or takes the one kept in the file from. The
// texts of the projects named in rewrite are written again.
func makePlan(ctx context.Context, s *syncer.Syncer, from string, rewrite []string) (*syncer.Plan, error) {
	if from == "" {
		return s.Plan(ctx, rewrite...)
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return nil, err
	}
	var projects []contentful.Project
	if err := json.Unmarshal(data, &projects); err != nil {
		return nil, fmt.Errorf("read %s: %w", from, err)
	}
	return s.PlanFrom(ctx, projects, rewrite...)
}

func savePlan(path string, plan *syncer.Plan) error {
	data, err := json.MarshalIndent(plan.Projects, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("save the plan: %w", err)
	}
	return nil
}

// describe is the plan as text, with every word the site would show.
func describe(plan *syncer.Plan) string {
	var out strings.Builder
	for i, p := range plan.Projects {
		place := "Featured"
		if !p.Featured {
			place = "More Projects"
		}
		fmt.Fprintf(&out, "%d. %s [%s, %s]\n", i+1, p.Name, place, p.Category)
		out.WriteString("   " + p.GithubURL + "\n")
		if p.LiveURL != "" {
			out.WriteString("   " + p.LiveURL + "\n")
		}
		out.WriteString("   Short: " + p.ShortDescription + "\n")
		out.WriteString("   Long: " + p.LongDescription + "\n")
		out.WriteString("   Technologies: " + strings.Join(p.Technologies, ", ") + "\n")
		out.WriteString("   Highlights:\n")
		for _, h := range p.Highlights {
			out.WriteString("     - " + h + "\n")
		}
		out.WriteString("\n")
	}
	for _, line := range []struct {
		label string
		names []string
	}{
		{"Written by OpenAI", plan.Written},
		{"New on the site", plan.Added},
		{"Leaving the site", plan.Removed},
		{"Half marked, ignored", plan.Ignored},
	} {
		if len(line.names) > 0 {
			out.WriteString(line.label + ": " + strings.Join(line.names, ", ") + "\n")
		}
	}
	return out.String()
}
