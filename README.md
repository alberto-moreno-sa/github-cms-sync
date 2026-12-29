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

## Day to day

Everything is done from the browser: [Actions → Sync GitHub Projects to Contentful](https://github.com/alberto-moreno-sa/github-cms-sync/actions/workflows/sync.yml)
→ **Run workflow**, and the `repositories` entry in Contentful. The site never changes without your approval.

### Put a new repository on the site

It takes two runs: the first one brings the repository to the list, the second one sends it to the site.

1. **Create it on GitHub**, public and with a good README: OpenAI writes its text from the README and
   the languages. Private repositories, forks and archived ones never enter the list.
2. **Run the workflow** with the options as they are. The repository appears in Contentful with
   `selected: false` and `order: 0`, and the site stays the same.
3. **Choose it in Contentful:** set `selected` to `true` and give it an `order`. To put it first, give
   it `1` and renumber the others. Saving is enough, the entry does not need to be published.
4. **Run the workflow again.** OpenAI writes the text of the new one; the others keep theirs.
5. **Read the result** in the summary page of the run, below the diagram of the two jobs.
6. **Approve it:** **Review deployments** → tick `production` → **Approve and deploy**. The site can
   take up to an hour to show it.

### Change what is already there

| To… | Do this |
|---|---|
| Change the order | Edit `order` in Contentful, run the workflow, approve |
| Take a project off the site | Set its `selected` to `false` and its `order` to `0`, run the workflow, approve |
| Write a text again | Run the workflow with the name of the repository in `rewrite`, read it, approve |
| Turn down a text | Do not approve; run the workflow again with that name in `rewrite` |
| Write every text again | Run the workflow with `force` ticked, read them, approve |

A text already on the site is not updated when its repository changes; use `rewrite` for that. When
nothing changes, the run says "No changes, the site already shows this." and asks for no approval.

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
- **Sync** — Runs only by hand, from the Actions tab, in two jobs:
  1. **Preview** refreshes the list in Contentful and writes in the summary of the run every text the
     site would show. If the site already shows that, the run ends there.
  2. **Publish** waits for approval and then publishes exactly what the preview shows. A newer run
     replaces one that is still waiting.

When starting it, `rewrite` takes the names of the repositories whose texts OpenAI writes again, and
`force` writes all of them.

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
    └── sync.yml         # Manual run: preview, approval, publish
```

## License

Copyright © 2026 Alberto Moreno.

Released under the GNU General Public License, version 2 only ([LICENSE](LICENSE)), the license the
Linux kernel uses. SPDX: `GPL-2.0-only`.
