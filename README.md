# github-cms-sync

Go service that syncs GitHub repositories to the Projects section of a CMS (currently Contentful). Uses Gemini AI to generate human-readable descriptions, highlights, and metadata for each project.

## How it works

1. **Fetch** public repos from GitHub (excludes forks, archived, and profile README repos)
2. **Collect** languages and READMEs concurrently for each repo
3. **Enrich** all projects in a single Gemini AI batch request — generates name, description, technologies, highlights, category, and gradient
4. **Rank** projects by recent activity, marking the top N as featured
5. **Sync** the enriched data to Contentful via the CMA (fetch-mutate-put pattern)
6. **Log** the build result as an audit entry in Contentful

## Choosing the repositories

`repositories` writes the list to choose from: one entry of the `repositories` content type, whose
JSON field `repositories` holds every public repository that is neither a fork nor archived, latest
push first.

```json
{ "name": "cdmx-lidar", "selected": false, "order": 0, "description": "…", "updatedAt": "2026-12-28" }
```

Set `selected` to `true` in Contentful for the ones you want, and `order` to their place on the site:
`1` goes first, and those left at `0` go after the numbered ones, latest push first. The list itself
is always by push date, whatever the `order`.

Running it again adds new repositories as `false` and keeps every `selected`, `order` and
`description` as you left them. It never publishes the entry nor touches the Projects section of the
site.

`sync` does not read this list yet, neither `selected` nor `order`: it still publishes the most recent
repositories.

## Requirements

- Go 1.25+
- [go-service-kit](https://github.com/alberto-moreno-sa/go-service-kit) (shared SDK)

## Configuration

Copy `.env.example` to `.env` and fill in the values:

| Variable | Required | Default | Description |
|---|---|---|---|
| `GITHUB_USERNAME` | No | `alberto-moreno-sa` | GitHub username to sync repos from |
| `GITHUB_TOKEN` | No | — | GitHub PAT (increases API rate limits) |
| `CONTENTFUL_SPACE_ID` | Yes | — | Contentful space ID |
| `CONTENTFUL_CMA_TOKEN` | Yes | — | Contentful Management API token |
| `CONTENTFUL_ENTRY_ID` | Yes | — | Entry ID or sectionId for the projects section |
| `GEMINI_API_KEY` | For `sync` | — | Google Gemini API key |
| `MAX_FEATURED` | No | `5` | Number of projects marked as featured |
| `MAX_PROJECTS` | No | `15` | Maximum number of projects to sync |
| `FORCE_UPDATE` | No | `false` | Force update all projects |

## Usage

```bash
# Build
make build

# Run sync
make run

# Or directly
go run . sync

# Refresh the list of repositories to choose from (--dry-run prints it instead)
go run . repositories

# Force update all projects
go run . sync --force
```

## CI/CD

- **CI** — Runs on push/PR to `main`: build, lint, test
- **Sync** — Weekly cron (Mondays 6:00 UTC) + manual dispatch with optional force update

### GitHub Actions Secrets

Set these in the repository settings:

- `CONTENTFUL_SPACE_ID`
- `CONTENTFUL_CMA_TOKEN`
- `CONTENTFUL_ENTRY_ID`
- `GEMINI_API_KEY`

`GITHUB_TOKEN` is provided automatically by GitHub Actions.

## Project Structure

```
├── cmd/
│   ├── root.go          # Cobra root command
│   ├── repositories.go  # Refresh the selection list
│   └── sync.go          # Sync command + build log
├── internal/
│   ├── config/          # Environment configuration
│   ├── contentful/      # CMS client (Contentful)
│   ├── enricher/        # Gemini AI enrichment
│   ├── heuristic/       # Featured project ranking
│   ├── mapper/          # GitHub repo → internal model
│   ├── repolist/        # The list of repositories to choose from
│   └── syncer/          # Pipeline orchestrator
├── main.go
└── .github/workflows/
    ├── ci.yml           # Build + lint + test
    └── sync.yml         # Scheduled sync
```

## License

Private repository.
