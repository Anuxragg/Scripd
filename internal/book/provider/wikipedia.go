package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/scripd-app/scripd/internal/book"
)

const defaultWikipediaBaseURL = "https://en.wikipedia.org"

// Wikipedia fetches book article extracts as a catalog summary fallback.
type Wikipedia struct {
	client  *http.Client
	baseURL string
}

// NewWikipedia creates a Wikipedia book summary provider.
func NewWikipedia(client *http.Client, baseURL string) *Wikipedia {
	if client == nil {
		client = &http.Client{Timeout: 6 * time.Second}
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultWikipediaBaseURL
	}
	return &Wikipedia{
		client:  client,
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
	}
}

// Lookup finds a book-relevant Wikipedia article summary for lookup.
func (p *Wikipedia) Lookup(ctx context.Context, lookup book.DescriptionLookup) (book.DescriptionResult, error) {
	baseTitle := stripTitleSubtitle(lookup.Title)
	if strings.TrimSpace(baseTitle) == "" {
		return book.DescriptionResult{Source: "wikipedia"}, nil
	}

	searchTerms := `"` + baseTitle + `"`
	if len(lookup.Authors) > 0 && strings.TrimSpace(lookup.Authors[0]) != "" {
		searchTerms += " " + lookup.Authors[0]
	}
	searchTerms += " book"

	endpoint := fmt.Sprintf(
		"%s/w/api.php?action=query&list=search&srsearch=%s&srlimit=5&format=json",
		p.baseURL,
		url.QueryEscape(searchTerms),
	)
	body, status, err := p.get(ctx, endpoint)
	if err != nil {
		return book.DescriptionResult{}, err
	}
	if status != http.StatusOK {
		return book.DescriptionResult{}, fmt.Errorf("wikipedia search returned HTTP %d", status)
	}

	var searchPayload struct {
		Query struct {
			Search []struct {
				Title   string `json:"title"`
				Snippet string `json:"snippet"`
			} `json:"search"`
		} `json:"query"`
	}
	if err := json.Unmarshal(body, &searchPayload); err != nil {
		return book.DescriptionResult{}, fmt.Errorf("decode wikipedia search: %w", err)
	}

	for _, hit := range searchPayload.Query.Search {
		if !wikipediaCandidateMatchesTitle(baseTitle, hit.Title) {
			continue
		}
		summary, ok := p.fetchSummary(ctx, lookup, hit.Title)
		if ok {
			return book.DescriptionResult{Description: summary, Source: "wikipedia"}, nil
		}
	}

	return book.DescriptionResult{Source: "wikipedia"}, nil
}

func (p *Wikipedia) fetchSummary(ctx context.Context, lookup book.DescriptionLookup, pageTitle string) (string, bool) {
	slug := strings.ReplaceAll(strings.TrimSpace(pageTitle), " ", "_")
	if slug == "" {
		return "", false
	}
	endpoint := fmt.Sprintf("%s/api/rest_v1/page/summary/%s", p.baseURL, url.PathEscape(slug))
	body, status, err := p.get(ctx, endpoint)
	if err != nil || status != http.StatusOK {
		return "", false
	}

	var payload struct {
		Type        string `json:"type"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Extract     string `json:"extract"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", false
	}
	if payload.Type != "" && payload.Type != "standard" {
		return "", false
	}
	cleaned := cleanSummaryText(payload.Extract)
	if !isUsefulSummary(cleaned) {
		return "", false
	}
	if !wikipediaIsAboutBook(lookup, payload.Description, cleaned) {
		return "", false
	}
	return cleaned, true
}

func (p *Wikipedia) get(ctx context.Context, endpoint string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("create wikipedia request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", openLibraryUserAgent)

	resp, err := p.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, 0, err
		}
		return nil, 0, fmt.Errorf("request wikipedia: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maximumResponseBytes+1))
	if err != nil {
		return nil, 0, fmt.Errorf("read wikipedia response: %w", err)
	}
	if len(body) > maximumResponseBytes {
		return nil, 0, errors.New("wikipedia response exceeded size limit")
	}
	return body, resp.StatusCode, nil
}

func wikipediaCandidateMatchesTitle(baseTitle, pageTitle string) bool {
	cleanedPage := stripTitleSubtitle(pageTitle)
	return titleMatchScore(baseTitle, cleanedPage) || titleMatchScore(baseTitle, pageTitle)
}

func wikipediaIsAboutBook(lookup book.DescriptionLookup, shortDesc, extract string) bool {
	combined := strings.ToLower(shortDesc + " " + extract)
	hasBookWord := false
	for _, kw := range []string{"novel", "book", "memoir", "fantasy", "fiction", "thriller", "mystery", "romance", "biography", "nonfiction", "non-fiction", "written by", "published"} {
		if strings.Contains(combined, kw) {
			hasBookWord = true
			break
		}
	}
	if !hasBookWord {
		return false
	}
	if len(lookup.Authors) == 0 {
		return true
	}
	normExtract := normalizeMatchTitle(extract)
	for _, author := range lookup.Authors {
		surname := significantAuthorSurname(strings.Fields(normalizeMatchTitle(author)))
		if surname != "" && strings.Contains(normExtract, surname) {
			return true
		}
	}
	return false
}
