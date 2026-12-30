package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/scripd-app/scripd/internal/book"
	"github.com/stretchr/testify/require"
)

func TestAppleBooksFetchChartParsesAndUpgradesArtwork(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/us/books/top-paid/10/books.json", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"feed": {
				"results": [
					{
						"id": "6470001",
						"name": "  The   Latest Novel  ",
						"artistName": "Jane Writer",
						"releaseDate": "2026-03-10",
						"artworkUrl100": "https://is1-ssl.mzstatic.com/image/thumb/Publication/v4/aa/bb/100x100bb.jpg",
						"url": "https://books.apple.com/us/book/id6470001",
						"genres": [
							{"genreId": "1001", "name": "Mysteries & Thrillers"}
						]
					},
					{
						"id": "6470002",
						"name": "",
						"artistName": "Missing Title"
					}
				]
			}
		}`))
	}))
	defer server.Close()

	client := NewAppleBooks(server.Client(), server.URL)
	items, err := client.FetchChart(context.Background(), "top-paid", 10)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "The Latest Novel", items[0].Title)
	require.Equal(t, []string{"Jane Writer"}, items[0].Authors)
	require.NotNil(t, items[0].PublishedYear)
	require.Equal(t, 2026, *items[0].PublishedYear)
	require.NotNil(t, items[0].CoverURL)
	require.Equal(t, "https://is1-ssl.mzstatic.com/image/thumb/Publication/v4/aa/bb/600x900bb.jpg", *items[0].CoverURL)
	require.Equal(t, []string{"Mysteries & Thrillers"}, items[0].Genres)
	require.Nil(t, items[0].Description)
}

func TestAppleBooksFetchChartEnrichesBatchDescriptionsAndLookup(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/us/books/top-paid/5/books.json":
			_, _ = w.Write([]byte(`{
				"feed": {
					"results": [
						{
							"id": "6470001",
							"name": "Big Little Truths: Reese's Book Club",
							"artistName": "Jane Writer",
							"releaseDate": "2026-03-10",
							"artworkUrl100": "https://is1-ssl.mzstatic.com/image/thumb/100x100bb.jpg"
						}
					]
				}
			}`))
		case "/lookup":
			require.Equal(t, "6470001", r.URL.Query().Get("id"))
			_, _ = w.Write([]byte(`{
				"results": [
					{
						"trackId": 6470001,
						"trackName": "Big Little Truths",
						"artistName": "Jane Writer",
						"description": "<p>A gripping mystery about secrets buried in a coastal town.</p>"
					}
				]
			}`))
		case "/search":
			_, _ = w.Write([]byte(`{
				"results": [
					{
						"trackId": 6470001,
						"trackName": "Big Little Truths",
						"artistName": "Jane Writer",
						"artworkUrl100": "https://is1-ssl.mzstatic.com/image/thumb/Publication/v4/11/22/100x100bb.jpg",
						"releaseDate": "2026-03-10",
						"description": "<p>A gripping mystery about secrets buried in a coastal town.</p>"
					}
				]
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewAppleBooks(server.Client(), server.URL)
	client.SetLookupBaseURL(server.URL)

	items, err := client.FetchChart(context.Background(), "top-paid", 5)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.NotNil(t, items[0].Description)
	require.Equal(t, "A gripping mystery about secrets buried in a coastal town.", *items[0].Description)

	result, err := client.Lookup(context.Background(), book.DescriptionLookup{
		Title:   "Big Little Truths: Reese's Book Club",
		Authors: []string{"Jane Writer"},
	})
	require.NoError(t, err)
	require.Equal(t, "apple_books", result.Source)
	require.Equal(t, "A gripping mystery about secrets buried in a coastal town.", result.Description)

	coverURL, err := client.LookupCover(context.Background(), book.DescriptionLookup{
		Title:   "Big Little Truths: Reese's Book Club",
		Authors: []string{"Jane Writer"},
	})
	require.NoError(t, err)
	require.Equal(t, "https://is1-ssl.mzstatic.com/image/thumb/Publication/v4/11/22/600x900bb.jpg", coverURL)

	searched, err := client.SearchCatalog(context.Background(), "Big Little Truths", 5)
	require.NoError(t, err)
	require.Len(t, searched, 1)
	require.NotNil(t, searched[0].CoverURL)
	require.Equal(t, "https://is1-ssl.mzstatic.com/image/thumb/Publication/v4/11/22/600x900bb.jpg", *searched[0].CoverURL)
}
