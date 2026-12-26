package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSecureImageURL(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "Google books with curl and zoom 1 upgrades to zoom 0 and no edge",
			input:    "http://books.google.com/books/content?id=s1gVAAAAYAAJ&printsec=frontcover&img=1&zoom=1&edge=curl&source=gbs_api",
			expected: "https://books.google.com/books/content?id=s1gVAAAAYAAJ&img=1&printsec=frontcover&source=gbs_api&zoom=0",
		},
		{
			name:     "Google books already secure with zoom 5",
			input:    "https://books.google.com/books/content?id=xyz&zoom=5&edge=curl",
			expected: "https://books.google.com/books/content?id=xyz&zoom=0",
		},
		{
			name:     "Non google books URL preserved with HTTPS",
			input:    "http://covers.openlibrary.org/b/id/12345-L.jpg",
			expected: "https://covers.openlibrary.org/b/id/12345-L.jpg",
		},
		{
			name:     "Invalid URL returns empty",
			input:    "not a url",
			expected: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := secureImageURL(tc.input)
			require.Equal(t, tc.expected, got)
		})
	}
}

func TestGoogleBooksSearchCatalogNormalizesVolumes(t *testing.T) {
	volumes, err := (&GoogleBooks{apiKey: "test-key", client: newTestGoogleBooksClient(t)}).SearchCatalog(
		context.Background(), "subject:fiction", "newest", 10,
	)
	require.NoError(t, err)
	require.Len(t, volumes, 1)
	require.Equal(t, "Fresh Release", volumes[0].Title)
	require.Equal(t, []string{"Alex Author"}, volumes[0].Authors)
	require.NotNil(t, volumes[0].ISBN13)
	require.Equal(t, "9780123456789", *volumes[0].ISBN13)
	require.NotNil(t, volumes[0].PublishedYear)
	require.Equal(t, 2026, *volumes[0].PublishedYear)
	require.NotNil(t, volumes[0].Description)
	require.Equal(t, "A crisp synopsis.", *volumes[0].Description)
	require.Equal(t, []string{"Fiction"}, volumes[0].Genres)
}

func newTestGoogleBooksClient(t *testing.T) *http.Client {
	t.Helper()
	return &http.Client{
		Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "application/json")
			_, _ = rec.WriteString(`{
				"items": [
					{
						"volumeInfo": {
							"title": "Fresh Release",
							"authors": ["Alex Author"],
							"publishedDate": "2026-04-01",
							"description": "<p>A crisp synopsis.</p>",
							"categories": ["Fiction"],
							"industryIdentifiers": [{"type":"ISBN_13","identifier":"9780123456789"}],
							"imageLinks": {"thumbnail":"http://books.google.com/books/content?id=abc&zoom=1"}
						}
					},
					{
						"volumeInfo": {
							"title": "Study Guide: Fresh Release",
							"authors": ["Companion Author"],
							"publishedDate": "2026-04-02",
							"description": "A companion workbook.",
							"categories": ["Fiction"],
							"industryIdentifiers": [{"type":"ISBN_13","identifier":"9780123456790"}],
							"imageLinks": {"thumbnail":"http://books.google.com/books/content?id=noise&zoom=1"}
						}
					},
					{
						"volumeInfo": {
							"title": "Missing Cover Book",
							"authors": ["Someone"]
						}
					}
				]
			}`)
			resp := rec.Result()
			resp.Request = r
			return resp, nil
		}),
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}
