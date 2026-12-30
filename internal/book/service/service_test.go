package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/scripd-app/scripd/internal/book"
	"github.com/stretchr/testify/require"
)

func TestSearchPersistsProviderResultsAndReturnsScripdBooks(t *testing.T) {
	provider := &stubProvider{result: book.ProviderSearch{
		Total: 25,
		Books: []book.ImportedBook{
			{OpenLibraryKey: "OL123W", Title: "The Hobbit"},
			{OpenLibraryKey: "OL123W", Title: "duplicate work"},
		},
	}}
	repository := &stubRepository{upserted: book.Book{
		ID: "0c8c2ac1-e60f-4c79-a9c2-5c23a4407d3d", OpenLibraryKey: "OL123W", Title: "The Hobbit",
		Authors: []string{"J. R. R. Tolkien"}, MetadataSynced: time.Now().UTC(),
	}}
	service := New(provider, repository)

	result, err := service.Search(context.Background(), "  The   Hobbit  ", 2, 12)
	require.NoError(t, err)
	require.Equal(t, "The Hobbit", provider.query)
	require.Equal(t, 2, provider.page)
	require.Equal(t, 12, provider.limit)
	require.Len(t, repository.imports, 1)
	require.Equal(t, "OL123W", repository.imports[0].OpenLibraryKey)
	require.Equal(t, "open_library", result.Source)
	require.Equal(t, 25, result.Total)
	require.True(t, result.HasMore)
	require.Equal(t, repository.upserted.ID, result.Books[0].ID)
}

func TestSearchFallsBackToImportedCatalogOnProviderFailure(t *testing.T) {
	provider := &stubProvider{err: errors.New("Open Library timed out")}
	repository := &stubRepository{
		localBooks: []book.Book{{ID: "0c8c2ac1-e60f-4c79-a9c2-5c23a4407d3d", Title: "The Hobbit"}},
		localTotal: 1,
	}
	result, err := New(provider, repository).Search(context.Background(), "hobbit", 1, 12)
	require.NoError(t, err)
	require.Equal(t, "local_catalog", result.Source)
	require.Equal(t, 1, result.Total)
	require.False(t, result.HasMore)
	require.Len(t, result.Books, 1)
	require.Equal(t, "hobbit", repository.localQuery)
}

func TestSearchReturnsUnavailableWhenNoSourceCanAnswer(t *testing.T) {
	provider := &stubProvider{err: errors.New("upstream unavailable")}
	_, err := New(provider, &stubRepository{}).Search(context.Background(), "hobbit", 1, 12)
	require.ErrorIs(t, err, ErrCatalogUnavailable)
}

func TestSearchRejectsInvalidInputBeforeCallingDependencies(t *testing.T) {
	provider := &stubProvider{}
	repository := &stubRepository{}
	service := New(provider, repository)

	tests := []struct {
		query string
		page  int
		limit int
	}{
		{query: "x", page: 1, limit: 12},
		{query: "valid title", page: 0, limit: 12},
		{query: "valid title", page: MaximumPage + 1, limit: 12},
		{query: "valid title", page: 1, limit: MaximumLimit + 1},
		{query: "valid title", page: 1, limit: 0},
	}
	for _, test := range tests {
		_, err := service.Search(context.Background(), test.query, test.page, test.limit)
		require.ErrorIs(t, err, ErrInvalidInput)
	}
	require.Equal(t, 0, provider.calls)
	require.Empty(t, repository.imports)
	require.Empty(t, repository.localQuery)
}

func TestGetByIDRejectsMalformedIdentifierAndMapsMissingBooks(t *testing.T) {
	repository := &stubRepository{getErr: ErrNotFound}
	service := New(&stubProvider{}, repository)
	_, err := service.GetByID(context.Background(), "not-a-uuid")
	require.ErrorIs(t, err, ErrNotFound)
	require.Equal(t, 0, repository.getCalls)

	_, err = service.GetByID(context.Background(), "0c8c2ac1-e60f-4c79-a9c2-5c23a4407d3d")
	require.ErrorIs(t, err, ErrNotFound)
	require.Equal(t, 1, repository.getCalls)
}

type stubProvider struct {
	mu     sync.Mutex
	result book.ProviderSearch
	err    error
	calls  int
	query  string
	page   int
	limit  int
}

func (s *stubProvider) Search(_ context.Context, query string, page, limit int) (book.ProviderSearch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.query, s.page, s.limit = query, page, limit
	return s.result, s.err
}

type stubRepository struct {
	mu         sync.Mutex
	upserted   book.Book
	imports    []book.ImportedBook
	localBooks []book.Book
	localTotal int
	localQuery string
	getResult  book.Book
	getErr     error
	getCalls   int
}

func (s *stubRepository) Upsert(_ context.Context, imported book.ImportedBook) (book.Book, error) {
	s.mu.Lock()
	s.imports = append(s.imports, imported)
	s.mu.Unlock()
	if s.upserted.ID != "" {
		return s.upserted, nil
	}
	return book.Book{
		ID:             imported.Title,
		OpenLibraryKey: imported.OpenLibraryKey,
		ISBN13:         imported.ISBN13,
		Title:          imported.Title,
		Authors:        imported.Authors,
		CoverURL:       imported.CoverURL,
		PublishedYear:  imported.PublishedYear,
		Description:    imported.Description,
	}, nil
}

func (s *stubRepository) SearchLocal(_ context.Context, query string, _, _ int) ([]book.Book, int, error) {
	s.localQuery = query
	return s.localBooks, s.localTotal, nil
}

func (s *stubRepository) GetByID(context.Context, string) (book.Book, error) {
	s.getCalls++
	return s.getResult, s.getErr
}

type stubAppleProvider struct {
	paidCalls int
}

func (s *stubAppleProvider) FetchChart(_ context.Context, chartType string, _ int) ([]book.ImportedBook, error) {
	cover := "https://is1-ssl.mzstatic.com/image/thumb/cover.jpg"
	yearCurrent := time.Now().Year()
	if chartType == "top-paid" {
		s.paidCalls++
		return []book.ImportedBook{
			{Title: "Shared Bestseller", Authors: []string{"Writer One"}, CoverURL: &cover, PublishedYear: &yearCurrent},
			{Title: "Chart Hit Two", Authors: []string{"Writer Two"}, CoverURL: &cover, PublishedYear: &yearCurrent},
			{Title: "Chart Hit Three", Authors: []string{"Writer Three"}, CoverURL: &cover, PublishedYear: &yearCurrent},
			{Title: "Chart Hit Four", Authors: []string{"Writer Four"}, CoverURL: &cover, PublishedYear: &yearCurrent},
			{Title: "Chart Hit Five", Authors: []string{"Writer Five"}, CoverURL: &cover, PublishedYear: &yearCurrent},
			{Title: "Chart Hit Six", Authors: []string{"Writer Six"}, CoverURL: &cover, PublishedYear: &yearCurrent},
		}, nil
	}
	return []book.ImportedBook{
		{Title: "Shared Bestseller", Authors: []string{"Writer One"}, CoverURL: &cover, PublishedYear: &yearCurrent},
		{Title: "SciFi Free Hit", Authors: []string{"Genre Writer"}, CoverURL: &cover, PublishedYear: &yearCurrent, Genres: []string{"Sci-Fi & Fantasy"}},
		{Title: "Mystery Free Hit", Authors: []string{"Genre Writer"}, CoverURL: &cover, PublishedYear: &yearCurrent, Genres: []string{"Mysteries & Thrillers"}},
		{Title: "Literary Free Hit", Authors: []string{"Genre Writer"}, CoverURL: &cover, PublishedYear: &yearCurrent, Genres: []string{"Fiction & Literature"}},
		{Title: "Romance Free Hit", Authors: []string{"Genre Writer"}, CoverURL: &cover, PublishedYear: &yearCurrent, Genres: []string{"Romance"}},
	}, nil
}

type stubGoogleCatalog struct{}

func (s *stubGoogleCatalog) SearchCatalog(_ context.Context, query, _ string, _ int) ([]book.ImportedBook, error) {
	cover := "https://books.google.com/cover.jpg"
	yearCurrent := time.Now().Year()
	switch query {
	case "subject:fiction":
		return []book.ImportedBook{
			{Title: "Shared Bestseller: Deluxe Edition", Authors: []string{"Writer One"}, CoverURL: &cover, PublishedYear: &yearCurrent},
			{Title: "Newest Fiction", Authors: []string{"Writer Four"}, CoverURL: &cover, PublishedYear: &yearCurrent},
		}, nil
	case "subject:fiction bestseller":
		return []book.ImportedBook{
			{Title: "Editor Pick One", Authors: []string{"Editor Author"}, CoverURL: &cover, PublishedYear: &yearCurrent},
			{Title: "Editor Pick Two", Authors: []string{"Editor Author"}, CoverURL: &cover, PublishedYear: &yearCurrent},
			{Title: "Editor Pick Three", Authors: []string{"Editor Author"}, CoverURL: &cover, PublishedYear: &yearCurrent},
			{Title: "Editor Pick Four", Authors: []string{"Editor Author"}, CoverURL: &cover, PublishedYear: &yearCurrent},
			{Title: "Editor Pick Five", Authors: []string{"Editor Author"}, CoverURL: &cover, PublishedYear: &yearCurrent},
		}, nil
	case `subject:"science fiction" OR subject:fantasy`:
		return []book.ImportedBook{
			{Title: "Shared Bestseller", Authors: []string{"Writer One"}, CoverURL: &cover, PublishedYear: &yearCurrent, Genres: []string{"Science Fiction"}},
			{Title: "SciFi Odyssey", Authors: []string{"Writer Five"}, CoverURL: &cover, PublishedYear: &yearCurrent, Genres: []string{"Science Fiction"}},
		}, nil
	case "subject:mystery OR subject:thriller":
		return []book.ImportedBook{
			{Title: "Midnight Clue", Authors: []string{"Mystery Author"}, CoverURL: &cover, PublishedYear: &yearCurrent, Genres: []string{"Mystery"}},
		}, nil
	case `subject:"historical fiction" OR subject:"literary"`:
		return []book.ImportedBook{
			{Title: "Quiet Echoes", Authors: []string{"Literary Author"}, CoverURL: &cover, PublishedYear: &yearCurrent, Genres: []string{"Fiction"}},
		}, nil
	case "subject:romance":
		return []book.ImportedBook{
			{Title: "Summer Letters", Authors: []string{"Romance Author"}, CoverURL: &cover, PublishedYear: &yearCurrent, Genres: []string{"Romance"}},
		}, nil
	default:
		return nil, nil
	}
}

func TestDiscoverDeduplicatesAcrossSectionsAndCachesResults(t *testing.T) {
	apple := &stubAppleProvider{}
	cover := "https://covers.openlibrary.org/b/id/100-L.jpg"
	ol := &stubProvider{
		result: book.ProviderSearch{
			Books: []book.ImportedBook{
				{OpenLibraryKey: "OL1W", Title: "Shared Bestseller", Authors: []string{"Writer One"}, CoverURL: &cover},
				{OpenLibraryKey: "OL2W", Title: "OL Unique Book", Authors: []string{"Writer Six"}, CoverURL: &cover},
			},
		},
	}
	repo := &stubRepository{}
	svc := New(ol, repo, &stubDescAndGoogleCatalog{})
	svc.SetAppleBooks(apple)

	first, err := svc.Discover(context.Background())
	require.NoError(t, err)
	require.Len(t, first.TalkOfTheTown, 8)
	require.Len(t, first.EditorsPick, 5)
	require.NotEmpty(t, first.SciFiFantasy)
	require.NotEmpty(t, first.MysteryThriller)
	require.NotEmpty(t, first.LiteraryFiction)
	require.NotEmpty(t, first.RomanceClassics)

	hasTitle := func(list []book.Book, target string) bool {
		for _, item := range list {
			if item.Title == target {
				return true
			}
		}
		return false
	}
	require.True(t, hasTitle(first.SciFiFantasy, "SciFi Odyssey"))
	require.True(t, hasTitle(first.MysteryThriller, "Mystery Free Hit"))
	require.True(t, hasTitle(first.LiteraryFiction, "Literary Free Hit"))
	require.True(t, hasTitle(first.RomanceClassics, "Romance Free Hit"))

	seenTitles := make(map[string]struct{})
	for _, list := range [][]book.Book{
		first.TalkOfTheTown, first.EditorsPick, first.SciFiFantasy,
		first.MysteryThriller, first.LiteraryFiction, first.RomanceClassics,
	} {
		for _, b := range list {
			key := normalizeDiscoverBaseTitle(b.Title)
			_, dup := seenTitles[key]
			require.False(t, dup, "duplicate book found across sections: %s", b.Title)
			seenTitles[key] = struct{}{}
		}
	}

	// Second call must hit cache instead of querying Apple again
	_, err = svc.Discover(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, apple.paidCalls)
}

type stubDescAndGoogleCatalog struct {
	stubGoogleCatalog
}

func (s *stubDescAndGoogleCatalog) Lookup(context.Context, book.DescriptionLookup) (book.DescriptionResult, error) {
	return book.DescriptionResult{}, nil
}

type stubDescriptionFunc func(context.Context, book.DescriptionLookup) (book.DescriptionResult, error)

func (f stubDescriptionFunc) Lookup(ctx context.Context, lookup book.DescriptionLookup) (book.DescriptionResult, error) {
	return f(ctx, lookup)
}

type stubRepoWithDescriptionStore struct {
	stubRepository
	storedDesc     string
	backfilledDesc string
}

func (s *stubRepoWithDescriptionStore) FindStoredDescription(context.Context, book.DescriptionLookup) (string, error) {
	return s.storedDesc, nil
}

func (s *stubRepoWithDescriptionStore) BackfillDescription(_ context.Context, _ book.DescriptionLookup, description string) error {
	s.backfilledDesc = description
	return nil
}

func TestGetDescriptionFallsBackAcrossProvidersAndBackfillsCatalog(t *testing.T) {
	repo := &stubRepoWithDescriptionStore{}
	primary := stubDescriptionFunc(func(context.Context, book.DescriptionLookup) (book.DescriptionResult, error) {
		return book.DescriptionResult{}, ErrDescriptionUnavailable
	})
	secondary := stubDescriptionFunc(func(context.Context, book.DescriptionLookup) (book.DescriptionResult, error) {
		return book.DescriptionResult{Description: "Resolved from secondary provider.", Source: "apple_books"}, nil
	})

	svc := New(&stubProvider{}, repo, primary)
	svc.AddDescriptionProviders(secondary)

	res, err := svc.GetDescription(context.Background(), book.DescriptionLookup{
		Title:   "Recent Release",
		Authors: []string{"Jane Doe"},
	})
	require.NoError(t, err)
	require.Equal(t, "apple_books", res.Source)
	require.Equal(t, "Resolved from secondary provider.", res.Description)
	require.Equal(t, "Resolved from secondary provider.", repo.backfilledDesc)

	// Subsequent lookup returns stored catalog description directly without failing even if providers fail.
	repo.storedDesc = "Resolved from secondary provider."
	cachedRes, err := svc.GetDescription(context.Background(), book.DescriptionLookup{
		Title:   "Recent Release",
		Authors: []string{"Jane Doe"},
	})
	require.NoError(t, err)
	require.Equal(t, "catalog", cachedRes.Source)
	require.Equal(t, "Resolved from secondary provider.", cachedRes.Description)
}

func TestDiscoverEnrichesMissingDescriptionsBeforePersistence(t *testing.T) {
	apple := &stubAppleProvider{}
	cover := "https://covers.openlibrary.org/b/id/100-L.jpg"
	ol := &stubProvider{
		result: book.ProviderSearch{
			Books: []book.ImportedBook{
				{OpenLibraryKey: "OL99W", Title: "Needs Summary Book", Authors: []string{"Writer Z"}, CoverURL: &cover},
			},
		},
	}
	repo := &stubRepository{}
	svc := New(ol, repo, stubDescriptionFunc(func(_ context.Context, lookup book.DescriptionLookup) (book.DescriptionResult, error) {
		if lookup.Title == "Needs Summary Book" {
			return book.DescriptionResult{Description: "A freshly enriched synopsis.", Source: "open_library"}, nil
		}
		return book.DescriptionResult{Description: "Chart synopsis.", Source: "apple_books"}, nil
	}))
	svc.SetAppleBooks(apple)

	sections, err := svc.Discover(context.Background())
	require.NoError(t, err)
	var found *book.Book
	for idx := range sections.TalkOfTheTown {
		if sections.TalkOfTheTown[idx].Title == "Needs Summary Book" {
			found = &sections.TalkOfTheTown[idx]
			break
		}
	}
	require.NotNil(t, found)
	require.NotNil(t, found.Description)
	require.Equal(t, "A freshly enriched synopsis.", *found.Description)
}

type stubCoverFunc func(context.Context, book.DescriptionLookup) (string, error)

func (f stubCoverFunc) LookupCover(ctx context.Context, lookup book.DescriptionLookup) (string, error) {
	return f(ctx, lookup)
}

type stubDescWithCover struct {
	stubDescriptionFunc
	cover stubCoverFunc
}

func (s *stubDescWithCover) LookupCover(ctx context.Context, lookup book.DescriptionLookup) (string, error) {
	return s.cover(ctx, lookup)
}

type stubAppleSearchProvider struct {
	stubAppleProvider
}

func (s *stubAppleSearchProvider) SearchCatalog(_ context.Context, _ string, _ int) ([]book.ImportedBook, error) {
	fastCover := "https://is1-ssl.mzstatic.com/image/thumb/fast/600x900bb.jpg"
	return []book.ImportedBook{
		{Title: "Dune", Authors: []string{"Frank Herbert"}, CoverURL: &fastCover},
	}, nil
}

func TestGetCoverFallsBackAcrossProviders(t *testing.T) {
	svc := New(&stubProvider{}, &stubRepository{}, &stubDescWithCover{
		stubDescriptionFunc: func(context.Context, book.DescriptionLookup) (book.DescriptionResult, error) {
			return book.DescriptionResult{}, nil
		},
		cover: func(context.Context, book.DescriptionLookup) (string, error) {
			return "", ErrCoverUnavailable
		},
	})
	svc.AddCoverProviders(stubCoverFunc(func(context.Context, book.DescriptionLookup) (string, error) {
		return "https://is1-ssl.mzstatic.com/image/thumb/fallback/600x900bb.jpg", nil
	}))

	coverURL, err := svc.GetCover(context.Background(), book.DescriptionLookup{
		Title:   "Dune",
		Authors: []string{"Frank Herbert"},
	})
	require.NoError(t, err)
	require.Equal(t, "https://is1-ssl.mzstatic.com/image/thumb/fallback/600x900bb.jpg", coverURL)
}

func TestSearchEnrichesFastCoversAndCachesRepeatedQueries(t *testing.T) {
	slowCover := "https://covers.openlibrary.org/b/id/123-L.jpg?default=false"
	provider := &stubProvider{
		result: book.ProviderSearch{
			Total: 1,
			Books: []book.ImportedBook{
				{OpenLibraryKey: "OL893415W", Title: "Dune", Authors: []string{"Frank Herbert"}, CoverURL: &slowCover},
			},
		},
	}
	svc := New(provider, &stubRepository{})
	svc.SetAppleBooks(&stubAppleSearchProvider{})

	first, err := svc.Search(context.Background(), "Dune", 1, 12)
	require.NoError(t, err)
	require.Len(t, first.Books, 1)
	require.NotNil(t, first.Books[0].CoverURL)
	require.Equal(t, "https://is1-ssl.mzstatic.com/image/thumb/fast/600x900bb.jpg", *first.Books[0].CoverURL)

	second, err := svc.Search(context.Background(), "dune", 1, 12)
	require.NoError(t, err)
	require.Len(t, second.Books, 1)
	require.Equal(t, 1, provider.calls)
}
