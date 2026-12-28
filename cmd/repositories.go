package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/alberto-moreno-sa/github-cms-sync/internal/config"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/contentful"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/mapper"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/repolist"
	githubapi "github.com/alberto-moreno-sa/go-service-kit/github"
	"github.com/spf13/cobra"
)

var dryRunFlag bool

var repositoriesCmd = &cobra.Command{
	Use:   "repositories",
	Short: "Refresh the list of repositories to choose from in Contentful",
	Long: "Lists every public repository that is neither a fork nor archived, latest push first, in the\n" +
		"\"repositories\" entry in Contentful. New ones start with \"selected\": false; what was changed\n" +
		"there by hand is kept. It never touches the Projects section of the site.",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return fmt.Errorf("config: %w", err)
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Minute)
		defer cancel()
		return refreshRepositories(ctx, cfg, dryRunFlag)
	},
}

func init() {
	repositoriesCmd.Flags().BoolVar(&dryRunFlag, "dry-run", false, "Print the list without saving it")
	rootCmd.AddCommand(repositoriesCmd)
}

func refreshRepositories(ctx context.Context, cfg *config.Config, dryRun bool) error {
	gh := githubapi.NewClient(cfg.GitHubToken)
	cma := contentful.NewClient(cfg.SpaceID, cfg.CMAToken)

	all, err := gh.ListRepos(ctx, cfg.GitHubUsername)
	if err != nil {
		return fmt.Errorf("list repos: %w", err)
	}
	repos := mapper.FilterRepos(all, cfg.GitHubUsername)
	if len(repos) == 0 {
		return fmt.Errorf("GitHub returned no repositories for %s, leaving the list as it is", cfg.GitHubUsername)
	}

	read, err := cma.GetRepositories(ctx)
	if err != nil {
		return err
	}
	site, err := cma.GetProjects(ctx, cfg.EntryID)
	if err != nil {
		return fmt.Errorf("get projects: %w", err)
	}
	summaries := make(map[string]string, len(site.Projects))
	for _, p := range site.Projects {
		summaries[p.Slug] = p.ShortDescription
	}

	list := repolist.Build(repos, read.Repositories, summaries, func(name string) string {
		readme, err := gh.GetRepoREADME(ctx, cfg.GitHubUsername, name)
		if err != nil {
			log.Printf("WARNING: readme failed for %s: %v", name, err)
		}
		return readme
	})
	if lost := repolist.LostSelections(read.Repositories, list); len(lost) > 0 {
		log.Printf("WARNING: selected but no longer available: %s", strings.Join(lost, ", "))
	}

	if dryRun {
		out, err := json.MarshalIndent(list, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(out))
		return nil
	}

	id, err := cma.SaveRepositories(ctx, read, list)
	if err != nil {
		return err
	}
	log.Printf("Saved %d repositories in entry %s", len(list), id)
	return nil
}
