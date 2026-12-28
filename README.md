# github-cms-sync

Go service that puts the GitHub repositories you choose in the Projects section of a CMS (currently Contentful). You pick them and their order in Contentful; OpenAI writes the texts of the new ones.

## How it works

1. **List** — `repositories` writes every public repository to Contentful, to choose from
2. **Choose** — in Contentful, set `selected` and `order` on the ones you want
3. **Send** — `sync` publishes those, in that order, as the Projects section of the site

### 1. List

One entry of the `repositories` content type, whose JSON field `repositories` holds every public
repository that is neither a fork nor archived, latest push first:

```json
{ "name": "cdmx-lidar", "selected": false, "order": 0, "description": "…", "updatedAt": "2026-12-28" }
```

Running it again adds new repositories as `false` and keeps every `selected`, `order` and
`description` as you left them. It never publishes the entry nor touches the Projects section.

### 2. Choose

Only the repositories with `selected: true` **and** an `order` from `1` go to the site: `1` first, then
`2`, and so on. Whatever has `order: 0` stays out. A half marked one, selected without a number or
numbered without being selected, is left out and reported.

### 3. Send

- A project already on the site keeps its texts and links; OpenAI writes those of the new ones from
  their languages and README. `--force` writes every text again.
- `description` in the list only explains the repository there; it is not the text on the site.
- The first `MAX_FEATURED` are featured, shown in full; the rest go under "More Projects".
- **Whatever is not chosen leaves the site.** With nothing chosen, `sync` stops and changes nothing.
- `--dry-run` prints every text the site would show, without publishing it. OpenAI words them
  differently each time, so `--save` keeps that result in a file and `--from` publishes exactly it.
- `--rewrite name` writes only that project again; with `--from`, the others stay as reviewed.
- Each run is logged in Contentful as an audit entry.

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
| `OPENAI_API_KEY` | For new projects | — | OpenAI API key, only used when there is a text to write |
| `OPENAI_MODEL` | No | `gpt-6.2-sol` | OpenAI model |
| `MAX_FEATURED` | No | `5` | Number of projects marked as featured |
| `FORCE_UPDATE` | No | `false` | Write every text again, like `--force` |

## Usage

```bash
# Build
make build

# Refresh the list of repositories to choose from (--dry-run prints it instead)
go run . repositories

# Write every text with OpenAI and read the result, then publish that same result
go run . sync --force --dry-run --save plan.json
go run . sync --from plan.json

# Not happy with one of them? Write only that one again
go run . sync --from plan.json --rewrite cdmx-lidar --dry-run --save plan.json
```

## CI/CD

- **CI** — Runs on push/PR to `main`: build, lint, test
- **Sync** — Runs every Monday, and by hand from the Actions tab, in two jobs:
  1. **Preview** refreshes the list in Contentful and writes in the summary of the run every text the
     site would show. If the site already shows that, the run ends there.
  2. **Publish** waits for approval and then publishes exactly what the preview shows. A newer run
     replaces one that is still waiting.

By hand, `rewrite` takes the names of the repositories whose texts OpenAI writes again, and `force`
writes all of them. GitHub pauses the schedule after 60 days without activity in the repository.

### GitHub Actions Secrets

`production` requires approval and `preview` does not, so that there is something to read before
approving. Both only accept protected branches.

| Secret | `preview` | `production` |
|---|---|---|
| `CONTENTFUL_SPACE_ID` | Yes | Yes |
| `CONTENTFUL_CMA_TOKEN` | Yes | Yes |
| `CONTENTFUL_ENTRY_ID` | Yes | Yes |
| `OPENAI_API_KEY` | Yes | No |

`GITHUB_TOKEN` is provided automatically by GitHub Actions.

## Project Structure

```
├── cmd/
│   ├── root.go          # Cobra root command
│   ├── plan.go          # Print, keep and read back what the site would show
│   ├── repositories.go  # Refresh the selection list
│   └── sync.go          # Send the chosen ones to the site + build log
├── internal/
│   ├── config/          # Environment configuration
│   ├── contentful/      # CMS client (Contentful)
│   ├── enricher/        # Project texts written by OpenAI
│   ├── mapper/          # GitHub repo → internal model
│   ├── repolist/        # The list of repositories to choose from
│   └── syncer/          # Pipeline orchestrator
├── main.go
└── .github/workflows/
    ├── ci.yml           # Build + lint + test
    └── sync.yml         # Weekly or manual run: preview, approval, publish
```

## License

Private repository.
