package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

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
}
