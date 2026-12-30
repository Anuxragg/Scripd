package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/scripd-app/scripd/internal/book"
	"github.com/stretchr/testify/require"
)

func TestWikipediaLookupReturnsBookSummaryAndRejectsNonBookPages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/w/api.php":
			_, _ = w.Write([]byte(`{
				"query": {
					"search": [
						{"title": "Aurora"},
						{"title": "Aurora (novel)"}
					]
				}
			}`))
		case "/api/rest_v1/page/summary/Aurora":
			_, _ = w.Write([]byte(`{
				"type": "standard",
				"title": "Aurora",
				"description": "Natural light display in Earth's sky",
				"extract": "An aurora is a natural light display in the sky in high-latitude regions."
			}`))
		case "/api/rest_v1/page/summary/Aurora_(novel)":
			_, _ = w.Write([]byte(`{
				"type": "standard",
				"title": "Aurora (novel)",
				"description": "2015 science fiction novel by Kim Stanley Robinson",
				"extract": "Aurora is a 2015 science fiction novel by Kim Stanley Robinson about a generation ship traveling to Tau Ceti."
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewWikipedia(server.Client(), server.URL)
	result, err := client.Lookup(context.Background(), book.DescriptionLookup{
		Title:   "Aurora",
		Authors: []string{"Kim Stanley Robinson"},
	})
	require.NoError(t, err)
	require.Equal(t, "wikipedia", result.Source)
	require.Contains(t, result.Description, "Kim Stanley Robinson")
}
