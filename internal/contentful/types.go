package contentful

// Project represents a project entry for the CMS.
type Project struct {
	Name             string   `json:"name"`
	Slug             string   `json:"slug"`
	ShortDescription string   `json:"shortDescription"`
	LongDescription  string   `json:"longDescription"`
	GithubURL        string   `json:"githubUrl"`
	LiveURL          string   `json:"liveUrl,omitempty"`
	ImageURL         string   `json:"imageUrl,omitempty"`
	Technologies     []string `json:"technologies"`
	Highlights       []string `json:"highlights"`
	Featured         bool     `json:"featured"`
	Gradient         string   `json:"gradient"`
	Category         string   `json:"category"`
}

// ProjectsResult holds the fetched projects along with entry metadata
// needed for the fetch-mutate-put update pattern.
type ProjectsResult struct {
	Projects  []Project
	EntryID   string
	Version   int
	RawFields map[string]interface{}
}

// Repository is one line of the selection list: a public repository, whether
// it should be on the site and in which place. Order counts from 1; 0 means no
// place was given. Neither has omitempty on purpose, they have to be there to
// be edited by hand in Contentful.
type Repository struct {
	Name        string `json:"name"`
	Selected    bool   `json:"selected"`
	Order       int    `json:"order"`
	Description string `json:"description"`
	UpdatedAt   string `json:"updatedAt"`
}

// RepositoriesResult holds the selection list along with entry metadata
// needed for the fetch-mutate-put update pattern. EntryID is empty when the
// entry does not exist yet.
type RepositoriesResult struct {
	Repositories []Repository
	EntryID      string
	Version      int
	RawFields    map[string]interface{}
}
