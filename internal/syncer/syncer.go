// Package syncer turns the repositories chosen in Contentful into the Projects
// section of the site.
package syncer

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/alberto-moreno-sa/github-cms-sync/internal/config"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/contentful"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/enricher"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/mapper"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/repolist"
	githubapi "github.com/alberto-moreno-sa/go-service-kit/github"
)

// SyncStats holds the results of a sync run.
type SyncStats struct {
	NewAdded int
	Total    int
	Status   string
}

// Plan is what the site would show, worked out without saving anything.
type Plan struct {
	Projects []contentful.Project
	Added    []string // not on the site today
	Removed  []string // on the site today, not chosen
	Written  []string // texts written by OpenAI in this run
	Ignored  []string // half marked in the list, left out

	read *contentful.ProjectsResult
}

// Syncer orchestrates the chosen repositories → site pipeline.
type Syncer struct {
	cfg    *config.Config
	github *githubapi.Client
	cma    *contentful.Client
	writer *enricher.Writer
}

// New creates a new Syncer.
func New(cfg *config.Config, gh *githubapi.Client, cma *contentful.Client, writer *enricher.Writer) *Syncer {
	return &Syncer{cfg: cfg, github: gh, cma: cma, writer: writer}
}

// Plan works out the projects of the site: the numbered repositories in their
// order, the first MaxFeatured of them featured. A project already on the site
// keeps its texts and links; OpenAI writes the missing ones, or all of them
// with ForceUpdate.
func (s *Syncer) Plan(ctx context.Context) (*Plan, error) {
	list, err := s.cma.GetRepositories(ctx)
	if err != nil {
		return nil, err
	}
	chosen, ignored := repolist.Chosen(list.Repositories)
	if len(chosen) == 0 {
		return nil, errors.New("no repository is selected and numbered in Contentful, leaving the site as it is")
	}

	site, err := s.cma.GetProjects(ctx, s.cfg.EntryID)
	if err != nil {
		return nil, fmt.Errorf("get projects: %w", err)
	}
	current := make(map[string]contentful.Project, len(site.Projects))
	for _, p := range site.Projects {
		current[p.Slug] = p
	}

	written, err := s.write(ctx, chosen, current)
	if err != nil {
		return nil, err
	}

	projects := make([]contentful.Project, 0, len(chosen))
	var rewritten []string
	for i, repo := range chosen {
		project := current[repo.Name]
		if text, ok := written[repo.Name]; ok {
			project = merge(project, text)
			rewritten = append(rewritten, repo.Name)
		}
		project.Featured = i < s.cfg.MaxFeatured
		projects = append(projects, project)
	}

	plan := compare(site, projects)
	plan.Written, plan.Ignored = rewritten, ignored
	return plan, nil
}

// PlanFrom is the plan of projects already reviewed, taken as they are.
func (s *Syncer) PlanFrom(ctx context.Context, projects []contentful.Project) (*Plan, error) {
	if len(projects) == 0 {
		return nil, errors.New("there are no projects to publish, leaving the site as it is")
	}
	site, err := s.cma.GetProjects(ctx, s.cfg.EntryID)
	if err != nil {
		return nil, fmt.Errorf("get projects: %w", err)
	}
	return compare(site, projects), nil
}

func compare(site *contentful.ProjectsResult, projects []contentful.Project) *Plan {
	plan := &Plan{Projects: projects, read: site}
	before := make(map[string]bool, len(site.Projects))
	for _, p := range site.Projects {
		before[p.Slug] = true
	}
	after := make(map[string]bool, len(projects))
	for _, p := range projects {
		after[p.Slug] = true
		if !before[p.Slug] {
			plan.Added = append(plan.Added, p.Slug)
		}
	}
	for _, p := range site.Projects {
		if !after[p.Slug] {
			plan.Removed = append(plan.Removed, p.Slug)
		}
	}
	return plan
}

// Publish saves the plan as the site's Projects section and publishes it. It
// is rejected if the section was edited after the plan was made.
func (s *Syncer) Publish(ctx context.Context, plan *Plan) (*SyncStats, error) {
	version, err := s.cma.UpdateProjects(ctx, plan.read, plan.Projects)
	if err != nil {
		return nil, fmt.Errorf("update projects: %w", err)
	}
	if err := s.cma.PublishEntry(ctx, plan.read.EntryID, version); err != nil {
		return nil, fmt.Errorf("publish: %w", err)
	}
	return &SyncStats{NewAdded: len(plan.Added), Total: len(plan.Projects), Status: "success"}, nil
}

// write returns the projects whose texts are missing on the site, by name.
// GitHub is only asked when there is something to write.
func (s *Syncer) write(ctx context.Context, chosen []contentful.Repository, current map[string]contentful.Project) (map[string]contentful.Project, error) {
	var pending []string
	for _, r := range chosen {
		if _, onSite := current[r.Name]; !onSite || s.cfg.ForceUpdate {
			pending = append(pending, r.Name)
		}
	}
	if len(pending) == 0 {
		return nil, nil
	}

	all, err := s.github.ListRepos(ctx, s.cfg.GitHubUsername)
	if err != nil {
		return nil, fmt.Errorf("list repos: %w", err)
	}
	public := make(map[string]githubapi.Repo, len(all))
	for _, r := range all {
		public[r.Name] = r
	}

	written := make(map[string]contentful.Project, len(pending))
	for _, name := range pending {
		repo, ok := public[name]
		if !ok {
			return nil, fmt.Errorf("%s is chosen in Contentful but is not a public repository of %s", name, s.cfg.GitHubUsername)
		}
		log.Printf("Writing the texts of %s...", name)
		project, err := s.writer.Write(ctx, s.details(ctx, repo))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		written[name] = project
	}
	return written, nil
}

func (s *Syncer) details(ctx context.Context, repo githubapi.Repo) mapper.RawProject {
	languages, err := s.github.GetRepoLanguages(ctx, s.cfg.GitHubUsername, repo.Name)
	if err != nil {
		log.Printf("WARNING: languages failed for %s: %v", repo.Name, err)
	}
	readme, err := s.github.GetRepoREADME(ctx, s.cfg.GitHubUsername, repo.Name)
	if err != nil {
		log.Printf("WARNING: readme failed for %s: %v", repo.Name, err)
	}
	return mapper.ToRawProject(repo, languages, readme)
}

// merge takes the written texts and keeps the links the site already had,
// which are set by hand.
func merge(onSite, text contentful.Project) contentful.Project {
	if onSite.LiveURL != "" {
		text.LiveURL = onSite.LiveURL
	}
	text.ImageURL = onSite.ImageURL
	return text
}
