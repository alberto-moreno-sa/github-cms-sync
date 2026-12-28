package cmd

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"github.com/alberto-moreno-sa/github-cms-sync/internal/config"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/contentful"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/enricher"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/syncer"
	servicekit "github.com/alberto-moreno-sa/go-service-kit/contentful"
	githubapi "github.com/alberto-moreno-sa/go-service-kit/github"
	"github.com/spf13/cobra"
)

var forceFlag, syncDryRunFlag bool

var syncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Send the repositories chosen in Contentful to the site",
	Long: "Publishes the Projects section of the site with the repositories that are selected and numbered in\n" +
		"the \"repositories\" entry, in that order. Projects already on the site keep their texts; OpenAI\n" +
		"writes those of the new ones. Whatever is not chosen leaves the site.",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return fmt.Errorf("config: %w", err)
		}

		if forceFlag {
			cfg.ForceUpdate = true
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()

		// Initialize clients
		ghClient := githubapi.NewClient(cfg.GitHubToken)
		cmaClient := contentful.NewClient(cfg.SpaceID, cfg.CMAToken)

		// Run sync
		s := syncer.New(cfg, ghClient, cmaClient, enricher.New(cfg.OpenAIAPIKey, cfg.OpenAIModel))
		plan, err := s.Plan(ctx)
		if err != nil {
			return fmt.Errorf("sync: %w", err)
		}
		printPlan(cmd.OutOrStdout(), plan)
		if syncDryRunFlag {
			return nil
		}

		stats, err := s.Publish(ctx, plan)
		if err != nil {
			return fmt.Errorf("sync: %w", err)
		}

		log.Printf("Sync complete: %d projects (%d new)", stats.Total, stats.NewAdded)

		// Record build log (non-fatal)
		recordBuildLog(ctx, cmaClient, cfg, stats)

		return nil
	},
}

func init() {
	syncCmd.Flags().BoolVar(&forceFlag, "force", false, "Write every text again with OpenAI")
	syncCmd.Flags().BoolVar(&syncDryRunFlag, "dry-run", false, "Print what the site would show without saving it")
	rootCmd.AddCommand(syncCmd)
}

func printPlan(w io.Writer, plan *syncer.Plan) {
	var out strings.Builder
	fmt.Fprintln(&out, "The site would show:")
	for i, p := range plan.Projects {
		place := "featured"
		if !p.Featured {
			place = "more projects"
		}
		fmt.Fprintf(&out, "%3d. %s (%s): %s\n", i+1, p.Slug, place, p.ShortDescription)
	}
	for _, line := range []struct {
		label string
		names []string
	}{
		{"New on the site", plan.Added},
		{"Written by OpenAI", plan.Written},
		{"Leaving the site", plan.Removed},
		{"Half marked, ignored", plan.Ignored},
	} {
		if len(line.names) > 0 {
			fmt.Fprintf(&out, "%s: %s\n", line.label, strings.Join(line.names, ", "))
		}
	}
	if _, err := io.WriteString(w, out.String()); err != nil {
		log.Printf("WARNING: could not print the plan: %v", err)
	}
}

func recordBuildLog(ctx context.Context, cmaClient *contentful.Client, cfg *config.Config, stats *syncer.SyncStats) {
	log.Println("Recording build log...")

	const serviceName = "github-cms-sync"
	triggeredBy := "local"
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		triggeredBy = "github-actions"
	}

	logEntry := servicekit.BuildLogEntry{
		Service:         serviceName,
		Timestamp:       time.Now().UTC().Format(time.RFC3339),
		TriggeredBy:     triggeredBy,
		ForceUpdate:     cfg.ForceUpdate,
		TranslationUsed: false,
		NewAdded:        stats.NewAdded,
		TotalAfterSync:  stats.Total,
		Status:          stats.Status,
	}

	buildLogResult, err := cmaClient.GetBuildLog(ctx)
	if err != nil {
		log.Printf("WARNING: failed to fetch build log: %v", err)
		return
	}

	var ownEntries, otherEntries []servicekit.BuildLogEntry
	for _, e := range buildLogResult.Entries {
		if e.Service == serviceName {
			ownEntries = append(ownEntries, e)
		} else {
			otherEntries = append(otherEntries, e)
		}
	}
	if len(ownEntries) >= 3 {
		ownEntries = ownEntries[len(ownEntries)-2:]
	}
	allLogEntries := append(otherEntries, append(ownEntries, logEntry)...)

	var buildLogEntryID string
	var buildLogVersion int

	if buildLogResult.EntryID == "" {
		buildLogEntryID, buildLogVersion, err = cmaClient.CreateBuildLog(ctx, allLogEntries)
		if err != nil {
			log.Printf("WARNING: failed to create build log: %v", err)
			return
		}
	} else {
		buildLogEntryID = buildLogResult.EntryID
		buildLogVersion, err = cmaClient.UpdateBuildLog(ctx, buildLogResult, allLogEntries)
		if err != nil {
			log.Printf("WARNING: failed to update build log: %v", err)
			return
		}
	}

	if err := cmaClient.PublishEntry(ctx, buildLogEntryID, buildLogVersion); err != nil {
		log.Printf("WARNING: failed to publish build log: %v", err)
		return
	}

	log.Printf("Build log updated (%d total entries)", len(allLogEntries))
}
