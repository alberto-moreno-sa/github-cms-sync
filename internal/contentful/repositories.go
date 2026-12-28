package contentful

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	servicekit "github.com/alberto-moreno-sa/go-service-kit/contentful"
)

const (
	repositoriesType  = "repositories"
	repositoriesField = "repositories"
	defaultLocale     = "en-US"
)

// GetRepositories fetches the selection list. A space without the entry is not
// an error, but a list it cannot read is: saving over it would lose what was
// selected by hand.
func (c *Client) GetRepositories(ctx context.Context) (*RepositoriesResult, error) {
	params := url.Values{}
	params.Set("content_type", repositoriesType)
	params.Set("sys.archivedVersion[exists]", "false")
	params.Set("limit", "2")

	body, err := c.send(ctx, http.MethodGet, "entries?"+params.Encode(), nil, nil)
	if err != nil {
		return nil, fmt.Errorf("get repositories: %w", err)
	}

	var found servicekit.EntriesResponse
	if err := json.Unmarshal(body, &found); err != nil {
		return nil, fmt.Errorf("decode repositories: %w", err)
	}
	if len(found.Items) == 0 {
		return &RepositoriesResult{}, nil
	}
	if len(found.Items) > 1 {
		return nil, fmt.Errorf("found more than one %q entry, keep only the one with your selection", repositoriesType)
	}

	entry := found.Items[0]
	list, err := decodeRepositories(entry.Fields[repositoriesField])
	if err != nil {
		return nil, fmt.Errorf("repositories entry %s: %w", entry.Sys.ID, err)
	}

	return &RepositoriesResult{
		Repositories: list,
		EntryID:      entry.Sys.ID,
		Version:      entry.Sys.Version,
		RawFields:    entry.Fields,
	}, nil
}

// SaveRepositories writes the list as a draft, creating the entry the first
// time, and returns the entry's ID. An update carries the version that was
// read, so an edit made in Contentful meanwhile is rejected, not overwritten.
func (c *Client) SaveRepositories(ctx context.Context, read *RepositoriesResult, list []Repository) (string, error) {
	fields := make(map[string]interface{}, len(read.RawFields)+1)
	for k, v := range read.RawFields {
		fields[k] = v
	}
	fields[repositoriesField] = map[string]interface{}{defaultLocale: list}

	if read.EntryID != "" {
		if _, err := c.UpdateEntry(ctx, read.EntryID, read.Version, fields); err != nil {
			return "", fmt.Errorf("update repositories: %w", err)
		}
		return read.EntryID, nil
	}

	payload, err := json.Marshal(map[string]interface{}{"fields": fields})
	if err != nil {
		return "", fmt.Errorf("marshal repositories: %w", err)
	}
	body, err := c.send(ctx, http.MethodPost, "entries", payload, map[string]string{
		"X-Contentful-Content-Type": repositoriesType,
	})
	if err != nil {
		return "", fmt.Errorf("create repositories: %w", err)
	}

	var created servicekit.EntryItem
	if err := json.Unmarshal(body, &created); err != nil {
		return "", fmt.Errorf("decode created entry: %w", err)
	}
	return created.Sys.ID, nil
}

func decodeRepositories(field interface{}) ([]Repository, error) {
	locales, ok := field.(map[string]interface{})
	if !ok || locales[defaultLocale] == nil {
		return nil, nil
	}
	raw, err := json.Marshal(locales[defaultLocale])
	if err != nil {
		return nil, err
	}
	var list []Repository
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("the list is not readable, check that every \"selected\" is true or false and every \"order\" a whole number, all without quotes: %w", err)
	}
	return list, nil
}

func (c *Client) send(ctx context.Context, method, path string, payload []byte, headers map[string]string) ([]byte, error) {
	endpoint := fmt.Sprintf("%s/spaces/%s/environments/master/%s", servicekit.CMABaseURL, c.SpaceID, path)

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/vnd.contentful.management.v1+json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response (%d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("CMA %s failed (%d): %s", method, resp.StatusCode, string(body))
	}
	return body, nil
}
