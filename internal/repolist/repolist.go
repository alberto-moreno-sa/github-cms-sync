// Package repolist builds the list of repositories that is ticked by hand in
// Contentful to choose which ones the site shows.
package repolist

import (
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/alberto-moreno-sa/github-cms-sync/internal/contentful"
	"github.com/alberto-moreno-sa/go-service-kit/github"
)

const maxDescription = 200

// Build lists repos by latest push. What was edited by hand in current, the
// flag, the order and the description, is kept; a repository seen for the first
// time starts unselected and is explained by, in this order, the summary the site
// already shows, GitHub's description or its README. readme is only called
// when the first two say nothing.
func Build(repos []github.Repo, current []contentful.Repository, siteSummaries map[string]string, readme func(name string) string) []contentful.Repository {
	known := make(map[string]contentful.Repository, len(current))
	for _, r := range current {
		known[r.Name] = r
	}

	ordered := append([]github.Repo(nil), repos...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].PushedAt.After(ordered[j].PushedAt)
	})

	list := make([]contentful.Repository, 0, len(ordered))
	for _, repo := range ordered {
		previous := known[repo.Name]
		description := previous.Description
		if description == "" {
			description = describe(repo, siteSummaries[repo.Name], readme)
		}
		list = append(list, contentful.Repository{
			Name:        repo.Name,
			Selected:    previous.Selected,
			Order:       previous.Order,
			Description: description,
			UpdatedAt:   repo.PushedAt.Format(time.DateOnly),
		})
	}
	return list
}

// LostSelections names the repositories that were selected and are no longer
// in the list, because they were archived, renamed, deleted or made private.
func LostSelections(before, after []contentful.Repository) []string {
	present := make(map[string]bool, len(after))
	for _, r := range after {
		present[r.Name] = true
	}
	var lost []string
	for _, r := range before {
		if r.Selected && !present[r.Name] {
			lost = append(lost, r.Name)
		}
	}
	return lost
}

func describe(repo github.Repo, siteSummary string, readme func(string) string) string {
	if siteSummary != "" {
		return siteSummary
	}
	if repo.Description != nil {
		text := strings.TrimSpace(*repo.Description)
		if text != "" && !strings.EqualFold(text, repo.Name) {
			return text
		}
	}
	return firstParagraph(readme(repo.Name))
}

var (
	markdownLink = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	emphasis     = strings.NewReplacer("**", "", "__", "", "`", "")
)

// firstParagraph returns the first prose of a README as plain text, past its
// title, badges, images, tables, HTML and code.
func firstParagraph(markdown string) string {
	var paragraph []string
	inCode := false
	for _, line := range strings.Split(markdown, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		prose := line != "" && !strings.ContainsAny(line[:1], "#<!|>=") &&
			!strings.HasPrefix(line, "[!") && !strings.HasPrefix(line, "---")
		if prose {
			paragraph = append(paragraph, line)
		} else if len(paragraph) > 0 {
			break
		}
	}
	text := markdownLink.ReplaceAllString(strings.Join(paragraph, " "), "$1")
	return truncate(emphasis.Replace(text))
}

func truncate(text string) string {
	runes := []rune(text)
	if len(runes) <= maxDescription {
		return text
	}
	cut := string(runes[:maxDescription-1])
	if i := strings.LastIndex(cut, " "); i > 0 {
		cut = cut[:i]
	}
	return cut + "…"
}

// Chosen returns the repositories for the site in their order: the selected
// ones numbered from 1. Two with the same number go by latest push, the order
// of the list. ignored names the half marked ones, selected without a number
// or numbered without being selected, which are left out.
func Chosen(list []contentful.Repository) (chosen []contentful.Repository, ignored []string) {
	for _, r := range list {
		switch {
		case r.Selected && r.Order > 0:
			chosen = append(chosen, r)
		case r.Selected || r.Order != 0:
			ignored = append(ignored, r.Name)
		}
	}
	sort.SliceStable(chosen, func(i, j int) bool { return chosen[i].Order < chosen[j].Order })
	return chosen, ignored
}
