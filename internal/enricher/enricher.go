// Package enricher writes the texts of a project for the site with OpenAI.
package enricher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/alberto-moreno-sa/github-cms-sync/internal/contentful"
	"github.com/alberto-moreno-sa/github-cms-sync/internal/mapper"
)

const (
	responsesURL   = "https://api.openai.com/v1/responses"
	requestTimeout = 2 * time.Minute
	maxReadmeChars = 12000
)

const systemPrompt = `You are a technical content writer for a software engineer's portfolio website.
You will receive one GitHub repository as JSON: its name, languages and README. Write in English, and
state only what the repository shows; do not invent features, numbers or impact.

- name: a human-readable project name derived from the repo name (e.g. "financial-dashboard" → "Financial Dashboard", "alberthiggs.com" → "alberthiggs.com").
- shortDescription: 1 brief phrase, max 200 characters. What the project is.
- longDescription: 2-3 sentences. What it does and its key technical decisions.
- technologies: specific technologies (frameworks, libraries, databases) found in the languages or the README. Do not list a generic term like "JavaScript" if a framework like "React" is more specific.
- highlights: 3-5 technical achievements, not features, each under 60 characters.
- category: the one that fits best.
- gradient: a Tailwind CSS gradient (from-{color}-500 to-{color}-600) matching the domain: finance emerald/teal, infrastructure cyan/blue, frontend purple/indigo, data amber/orange, games red/rose, libraries slate/gray.`

var categories = []string{"Web", "Backend", "Full-Stack", "Libraries", "DevOps", "Geospatial", "Game Dev", "Mobile"}

// ErrNoKey is returned when a text has to be written and there is no API key.
var ErrNoKey = errors.New("OPENAI_API_KEY is required to write the texts of a project")

type texts struct {
	Name             string   `json:"name"`
	ShortDescription string   `json:"shortDescription"`
	LongDescription  string   `json:"longDescription"`
	Technologies     []string `json:"technologies"`
	Highlights       []string `json:"highlights"`
	Category         string   `json:"category"`
	Gradient         string   `json:"gradient"`
}

// Writer writes project texts with OpenAI's Responses API.
type Writer struct {
	APIKey     string
	Model      string
	HTTPClient *http.Client
}

// New creates a Writer. The key is only checked when there is a text to write.
func New(apiKey, model string) *Writer {
	return &Writer{APIKey: apiKey, Model: model, HTTPClient: &http.Client{Timeout: requestTimeout}}
}

// Write returns the project for the site, with its texts written from the
// repository's languages and README.
func (w *Writer) Write(ctx context.Context, raw mapper.RawProject) (contentful.Project, error) {
	if w.APIKey == "" {
		return contentful.Project{}, ErrNoKey
	}

	repo, err := json.Marshal(map[string]interface{}{
		"name":      raw.Name,
		"languages": raw.Languages,
		"readme":    firstRunes(raw.ReadmeRaw, maxReadmeChars),
	})
	if err != nil {
		return contentful.Project{}, fmt.Errorf("marshal repository: %w", err)
	}
	answer, err := w.ask(ctx, string(repo))
	if err != nil {
		return contentful.Project{}, fmt.Errorf("openai: %w", err)
	}

	var t texts
	if err := json.Unmarshal([]byte(answer), &t); err != nil {
		return contentful.Project{}, fmt.Errorf("openai: the answer is not the JSON asked for: %w", err)
	}
	if t.Name == "" || t.LongDescription == "" {
		return contentful.Project{}, fmt.Errorf("openai: empty name or description for %s", raw.Name)
	}

	return contentful.Project{
		Name:             t.Name,
		Slug:             raw.Slug,
		ShortDescription: t.ShortDescription,
		LongDescription:  t.LongDescription,
		GithubURL:        raw.GitHubURL,
		LiveURL:          raw.LiveURL,
		Technologies:     orEmpty(t.Technologies),
		Highlights:       orEmpty(t.Highlights),
		Gradient:         t.Gradient,
		Category:         t.Category,
	}, nil
}

type response struct {
	Status            string `json:"status"`
	IncompleteDetails *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Output []struct {
		Type    string `json:"type"`
		Content []struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			Refusal string `json:"refusal"`
		} `json:"content"`
	} `json:"output"`
}

func (w *Writer) ask(ctx context.Context, repo string) (string, error) {
	payload, err := json.Marshal(map[string]interface{}{
		"model": w.Model,
		"input": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": repo},
		},
		"text": map[string]interface{}{"format": map[string]interface{}{
			"type":   "json_schema",
			"name":   "project_texts",
			"strict": true,
			"schema": schema(),
		}},
	})
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, responsesURL, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+w.APIKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := w.HTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read response (%d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("request failed (%d): %s", resp.StatusCode, string(body))
	}
	return outputText(body)
}

func outputText(body []byte) (string, error) {
	var r response
	if err := json.Unmarshal(body, &r); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}
	if r.Status != "completed" {
		reason := "unknown reason"
		if r.IncompleteDetails != nil {
			reason = r.IncompleteDetails.Reason
		}
		return "", fmt.Errorf("the answer is %s: %s", r.Status, reason)
	}
	for _, item := range r.Output {
		for _, part := range item.Content {
			switch part.Type {
			case "refusal":
				return "", fmt.Errorf("refused: %s", part.Refusal)
			case "output_text":
				return part.Text, nil
			}
		}
	}
	return "", errors.New("the answer has no text")
}

// schema is the JSON schema of texts. Strict mode wants every property
// required and no others allowed.
func schema() map[string]interface{} {
	str := map[string]interface{}{"type": "string"}
	list := map[string]interface{}{"type": "array", "items": str}
	return map[string]interface{}{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"name", "shortDescription", "longDescription", "technologies", "highlights", "category", "gradient"},
		"properties": map[string]interface{}{
			"name":             str,
			"shortDescription": str,
			"longDescription":  str,
			"technologies":     list,
			"highlights":       list,
			"category":         map[string]interface{}{"type": "string", "enum": categories},
			"gradient":         str,
		},
	}
}

func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func firstRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
