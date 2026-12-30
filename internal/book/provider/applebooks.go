package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/scripd-app/scripd/internal/book"
)

const (
	defaultAppleBooksBaseURL = "https://rss.marketingtools.apple.com/api/v2"
	defaultAppleLookupURL    = "https://itunes.apple.com"
)

var (
	appleYearPattern        = regexp.MustCompile(`\b(1[89]\d\d|20\d\d)\b`)
	appleArtworkSizePattern = regexp.MustCompile(`/\d+x\d+bb(\.[a-z0-9]+)$`)
)

// AppleBooks reads current Apple Books chart feeds in JSON format.
type AppleBooks struct {
	client        *http.Client
	baseURL       string
	lookupBaseURL string
}

// NewAppleBooks creates an AppleBooks RSS chart provider.
func NewAppleBooks(client *http.Client, baseURL string) *AppleBooks {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	lookupURL := ""
	if trimmed == "" {
		trimmed = defaultAppleBooksBaseURL
		lookupURL = defaultAppleLookupURL
	} else if trimmed == defaultAppleBooksBaseURL {
		lookupURL = defaultAppleLookupURL
	}
	return &AppleBooks{
		client:        client,
		baseURL:       trimmed,
		lookupBaseURL: lookupURL,
	}
}

// SetLookupBaseURL sets the iTunes Lookup/Search API base URL for chart enrichment and description lookups.
func (p *AppleBooks) SetLookupBaseURL(rawURL string) {
	p.lookupBaseURL = strings.TrimRight(strings.TrimSpace(rawURL), "/")
}

type appleFeedResponse struct {
	Feed struct {
		Results []appleFeedItem `json:"results"`
	} `json:"feed"`
}

type appleFeedItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ArtistName  string `json:"artistName"`
	ReleaseDate string `json:"releaseDate"`
	ArtworkURL  string `json:"artworkUrl100"`
	URL         string `json:"url"`
	Genres      []struct {
		GenreID string `json:"genreId"`
		Name    string `json:"name"`
	} `json:"genres"`
}

// FetchChart fetches top-paid or top-free books from Apple's US storefront feed.
func (p *AppleBooks) FetchChart(ctx context.Context, chartType string, limit int) ([]book.ImportedBook, error) {
	if limit < 1 {
		limit = 25
	}
	if limit > 100 {
		limit = 100
	}
	chartType = strings.TrimSpace(chartType)
	if chartType == "" {
		chartType = "top-paid"
	}

	endpoint := fmt.Sprintf("%s/us/books/%s/%d/books.json", p.baseURL, url.PathEscape(chartType), limit)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create Apple Books request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", openLibraryUserAgent)

	response, err := p.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("request Apple Books feed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("apple books returned HTTP %d", response.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, maximumResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read Apple Books response: %w", err)
	}
	if len(body) > maximumResponseBytes {
		return nil, errors.New("apple books response exceeded the size limit")
	}

	var payload appleFeedResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode Apple Books response: %w", err)
	}

	books := make([]book.ImportedBook, 0, len(payload.Feed.Results))
	bookIDs := make([]string, 0, len(payload.Feed.Results))
	for _, item := range payload.Feed.Results {
		title := cleanText(item.Name)
		author := cleanText(item.ArtistName)
		if title == "" || author == "" {
			continue
		}

		var coverURL *string
		if upgraded := upgradeAppleArtworkURL(item.ArtworkURL); upgraded != "" {
			coverURL = &upgraded
		}

		var publishedYear *int
		if match := appleYearPattern.FindStringSubmatch(item.ReleaseDate); len(match) == 2 {
			if parsed, convErr := strconv.Atoi(match[1]); convErr == nil {
				publishedYear = &parsed
			}
		}

		genres := make([]string, 0, len(item.Genres))
		for _, g := range item.Genres {
			if name := cleanText(g.Name); name != "" {
				genres = append(genres, name)
			}
		}

		raw, _ := json.Marshal(map[string]any{
			"source":       "apple_books",
			"apple_id":     item.ID,
			"apple_url":    item.URL,
			"release_date": item.ReleaseDate,
			"genres":       genres,
		})

		books = append(books, book.ImportedBook{
			Title:         title,
			Authors:       []string{author},
			CoverURL:      coverURL,
			PublishedYear: publishedYear,
			Genres:        genres,
			RawMetadata:   raw,
		})
		bookIDs = append(bookIDs, strings.TrimSpace(item.ID))
	}

	if p.lookupBaseURL != "" && len(bookIDs) > 0 {
		descriptions := p.fetchBatchDescriptions(ctx, bookIDs)
		for idx, id := range bookIDs {
			if desc, ok := descriptions[id]; ok {
				copyDesc := desc
				books[idx].Description = &copyDesc
			}
		}
	}

	return books, nil
}

// SearchCatalog searches Apple Books / iTunes ebooks and normalizes fast Apple CDN covers and synopses.
func (p *AppleBooks) SearchCatalog(ctx context.Context, query string, limit int) ([]book.ImportedBook, error) {
	if p.lookupBaseURL == "" {
		return nil, book.ErrDescriptionUnavailable
	}
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil, nil
	}
	if limit < 1 {
		limit = 12
	}
	if limit > 25 {
		limit = 25
	}

	endpoint := fmt.Sprintf("%s/search?media=ebook&country=us&limit=%d&term=%s", p.lookupBaseURL, limit, url.QueryEscape(trimmed))
	items, err := p.fetchLookupItems(ctx, endpoint)
	if err != nil {
		return nil, err
	}

	books := make([]book.ImportedBook, 0, len(items))
	for _, item := range items {
		title := cleanText(item.TrackName)
		author := cleanText(item.ArtistName)
		if title == "" || author == "" {
			continue
		}
		coverURL := upgradeAppleArtworkURL(item.ArtworkURL100)
		if coverURL == "" {
			continue
		}
		var descPtr *string
		if desc := cleanSummaryText(item.Description); isUsefulSummary(desc) {
			descPtr = &desc
		}
		var publishedYear *int
		if match := appleYearPattern.FindStringSubmatch(item.ReleaseDate); len(match) == 2 {
			if parsed, convErr := strconv.Atoi(match[1]); convErr == nil {
				publishedYear = &parsed
			}
		}
		books = append(books, book.ImportedBook{
			Title:         title,
			Authors:       []string{author},
			CoverURL:      &coverURL,
			PublishedYear: publishedYear,
			Description:   descPtr,
		})
	}
	return books, nil
}

// Lookup searches Apple Books / iTunes ebook metadata for a matching book summary.
func (p *AppleBooks) Lookup(ctx context.Context, lookup book.DescriptionLookup) (book.DescriptionResult, error) {
	if p.lookupBaseURL == "" {
		return book.DescriptionResult{}, book.ErrDescriptionUnavailable
	}

	item, err := p.findMatchingItem(ctx, lookup, func(candidate itunesLookupItem) bool {
		return isUsefulSummary(cleanSummaryText(candidate.Description))
	})
	if err != nil {
		return book.DescriptionResult{}, err
	}
	if item == nil {
		return book.DescriptionResult{Source: "apple_books"}, nil
	}
	return book.DescriptionResult{
		Description: cleanSummaryText(item.Description),
		Source:      "apple_books",
	}, nil
}

// LookupCover finds a fast Apple CDN cover URL matching the requested book.
func (p *AppleBooks) LookupCover(ctx context.Context, lookup book.DescriptionLookup) (string, error) {
	if p.lookupBaseURL == "" {
		return "", book.ErrCoverUnavailable
	}

	item, err := p.findMatchingItem(ctx, lookup, func(candidate itunesLookupItem) bool {
		return upgradeAppleArtworkURL(candidate.ArtworkURL100) != ""
	})
	if err != nil {
		return "", err
	}
	if item == nil {
		return "", book.ErrCoverUnavailable
	}
	return upgradeAppleArtworkURL(item.ArtworkURL100), nil
}

func (p *AppleBooks) findMatchingItem(
	ctx context.Context,
	lookup book.DescriptionLookup,
	accept func(itunesLookupItem) bool,
) (*itunesLookupItem, error) {
	if isbn := normalizeISBN(lookup.ISBN13); len(isbn) == 13 {
		endpoint := fmt.Sprintf("%s/lookup?isbn=%s", p.lookupBaseURL, url.QueryEscape(isbn))
		if items, err := p.fetchLookupItems(ctx, endpoint); err == nil {
			for i := range items {
				if accept(items[i]) {
					return &items[i], nil
				}
			}
		}
	}

	baseTitle := stripTitleSubtitle(lookup.Title)
	if baseTitle == "" {
		return nil, nil
	}

	queries := make([]string, 0, 2)
	if len(lookup.Authors) > 0 && strings.TrimSpace(lookup.Authors[0]) != "" {
		queries = append(queries, baseTitle+" "+lookup.Authors[0])
	}
	queries = append(queries, baseTitle)

	var lastErr error
	for _, term := range queries {
		endpoint := fmt.Sprintf("%s/search?media=ebook&country=us&limit=8&term=%s", p.lookupBaseURL, url.QueryEscape(term))
		items, err := p.fetchLookupItems(ctx, endpoint)
		if err != nil {
			lastErr = err
			continue
		}
		for i := range items {
			if !matchesCandidateBook(lookup, items[i].TrackName, []string{items[i].ArtistName}) {
				continue
			}
			if accept(items[i]) {
				return &items[i], nil
			}
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, nil
}

type itunesLookupItem struct {
	TrackID       int64  `json:"trackId"`
	TrackName     string `json:"trackName"`
	ArtistName    string `json:"artistName"`
	ArtworkURL100 string `json:"artworkUrl100"`
	ReleaseDate   string `json:"releaseDate"`
	Description   string `json:"description"`
}

func (p *AppleBooks) fetchBatchDescriptions(ctx context.Context, ids []string) map[string]string {
	out := make(map[string]string, len(ids))
	lookupCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	const batchSize = 50
	for start := 0; start < len(ids); start += batchSize {
		end := min(start+batchSize, len(ids))
		batch := make([]string, 0, end-start)
		for _, rawID := range ids[start:end] {
			if trimmed := strings.TrimSpace(rawID); trimmed != "" {
				batch = append(batch, trimmed)
			}
		}
		if len(batch) == 0 {
			continue
		}
		endpoint := fmt.Sprintf("%s/lookup?id=%s", p.lookupBaseURL, url.QueryEscape(strings.Join(batch, ",")))
		items, err := p.fetchLookupItems(lookupCtx, endpoint)
		if err != nil {
			continue
		}
		for _, item := range items {
			if item.TrackID <= 0 {
				continue
			}
			if desc := cleanSummaryText(item.Description); isUsefulSummary(desc) {
				out[strconv.FormatInt(item.TrackID, 10)] = desc
			}
		}
	}
	return out
}

func (p *AppleBooks) fetchLookupItems(ctx context.Context, endpoint string) ([]itunesLookupItem, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create Apple lookup request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", openLibraryUserAgent)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request Apple lookup: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("apple lookup returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maximumResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read Apple lookup response: %w", err)
	}
	if len(body) > maximumResponseBytes {
		return nil, errors.New("apple lookup response exceeded the size limit")
	}
	var payload struct {
		Results []itunesLookupItem `json:"results"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode Apple lookup response: %w", err)
	}
	return payload.Results, nil
}

func upgradeAppleArtworkURL(rawURL string) string {
	secured := secureImageURL(rawURL)
	if secured == "" {
		return ""
	}
	parsed, err := url.Parse(secured)
	if err != nil {
		return ""
	}
	parsed.Path = appleArtworkSizePattern.ReplaceAllString(parsed.Path, "/600x900bb$1")
	return parsed.String()
}
