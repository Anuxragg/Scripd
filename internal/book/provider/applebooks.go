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

const defaultAppleBooksBaseURL = "https://rss.marketingtools.apple.com/api/v2"

var (
	appleYearPattern        = regexp.MustCompile(`\b(1[89]\d\d|20\d\d)\b`)
	appleArtworkSizePattern = regexp.MustCompile(`/\d+x\d+bb(\.[a-z0-9]+)$`)
)

// AppleBooks reads current Apple Books chart feeds in JSON format.
type AppleBooks struct {
	client  *http.Client
	baseURL string
}

// NewAppleBooks creates an AppleBooks RSS chart provider.
func NewAppleBooks(client *http.Client, baseURL string) *AppleBooks {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultAppleBooksBaseURL
	}
	return &AppleBooks{
		client:  client,
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
	}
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
	}
	return books, nil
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
