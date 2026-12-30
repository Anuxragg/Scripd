package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/scripd-app/scripd/internal/book"
)

var (
	ErrInvalidInput           = errors.New("invalid book search input")
	ErrInvalidDescription     = errors.New("invalid book description lookup")
	ErrInvalidCoverLookup     = errors.New("invalid book cover lookup")
	ErrCatalogUnavailable     = errors.New("book catalog is unavailable")
	ErrDescriptionUnavailable = book.ErrDescriptionUnavailable
	ErrCoverUnavailable       = book.ErrCoverUnavailable
	ErrNotFound               = book.ErrNotFound
	bookIDPattern             = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

const (
	DefaultLimit        = 12
	MaximumLimit        = 20
	MaximumPage         = 1000
	searchCacheTTL      = 5 * time.Minute
	searchUpsertWorkers = 6
)

type provider interface {
	Search(context.Context, string, int, int) (book.ProviderSearch, error)
}

type repository interface {
	Upsert(context.Context, book.ImportedBook) (book.Book, error)
	SearchLocal(context.Context, string, int, int) ([]book.Book, int, error)
	GetByID(context.Context, string) (book.Book, error)
}

type descriptionProvider interface {
	Lookup(context.Context, book.DescriptionLookup) (book.DescriptionResult, error)
}

type coverProvider interface {
	LookupCover(context.Context, book.DescriptionLookup) (string, error)
}

type descriptionCacheRepository interface {
	GetDescriptionCache(context.Context, string) (book.DescriptionCacheEntry, bool, error)
	UpsertDescriptionCache(context.Context, book.DescriptionCacheEntry) error
}

type storedDescriptionRepository interface {
	FindStoredDescription(context.Context, book.DescriptionLookup) (string, error)
	BackfillDescription(context.Context, book.DescriptionLookup, string) error
}

type appleChartProvider interface {
	FetchChart(context.Context, string, int) ([]book.ImportedBook, error)
}

type appleSearchProvider interface {
	SearchCatalog(context.Context, string, int) ([]book.ImportedBook, error)
}

type googleCatalogProvider interface {
	SearchCatalog(context.Context, string, string, int) ([]book.ImportedBook, error)
}

type sortedProvider interface {
	SearchWithSort(context.Context, string, string, int, int) (book.ProviderSearch, error)
}

type Service struct {
	provider                  provider
	repository                repository
	descriptionProvider       descriptionProvider
	extraDescriptionProviders []descriptionProvider
	coverProvider             coverProvider
	extraCoverProviders       []coverProvider
	appleProvider             appleChartProvider
	googleCatalog             googleCatalogProvider
	coverCacheMu              sync.Mutex
	coverCache                map[string]coverCacheEntry
	searchCacheMu             sync.Mutex
	searchCache               map[string]searchCacheEntry
	discoverCacheMu           sync.Mutex
	discoverFetchMu           sync.Mutex
	discoverCache             *discoverCacheEntry
}

type coverCacheEntry struct {
	url       string
	expiresAt time.Time
}

type searchCacheEntry struct {
	page      SearchPage
	expiresAt time.Time
}

type discoverCacheEntry struct {
	sections  book.DiscoverSections
	expiresAt time.Time
}

type SearchPage struct {
	Books   []book.Book
	Page    int
	Limit   int
	Total   int
	HasMore bool
	Source  string
}

func New(provider provider, repository repository, descriptionProviders ...descriptionProvider) *Service {
	service := &Service{
		provider:    provider,
		repository:  repository,
		coverCache:  make(map[string]coverCacheEntry),
		searchCache: make(map[string]searchCacheEntry),
	}
	if len(descriptionProviders) > 0 {
		service.descriptionProvider = descriptionProviders[0]
		service.coverProvider, _ = descriptionProviders[0].(coverProvider)
		service.googleCatalog, _ = descriptionProviders[0].(googleCatalogProvider)
	}
	return service
}

// SetAppleBooks attaches the Apple Books RSS chart provider for home discovery feeds.
func (s *Service) SetAppleBooks(apple appleChartProvider) {
	s.appleProvider = apple
}

// AddDescriptionProviders registers additional ordered fallback summary providers.
func (s *Service) AddDescriptionProviders(providers ...descriptionProvider) {
	for _, p := range providers {
		if p != nil {
			s.extraDescriptionProviders = append(s.extraDescriptionProviders, p)
		}
	}
}

// AddCoverProviders registers additional ordered fallback cover lookup providers.
func (s *Service) AddCoverProviders(providers ...coverProvider) {
	for _, p := range providers {
		if p != nil {
			s.extraCoverProviders = append(s.extraCoverProviders, p)
		}
	}
}

func (s *Service) hasDescriptionProviders() bool {
	if s.descriptionProvider != nil {
		return true
	}
	return len(s.extraDescriptionProviders) > 0
}

func (s *Service) allDescriptionProviders() []descriptionProvider {
	out := make([]descriptionProvider, 0, 1+len(s.extraDescriptionProviders))
	if s.descriptionProvider != nil {
		out = append(out, s.descriptionProvider)
	}
	out = append(out, s.extraDescriptionProviders...)
	return out
}

func (s *Service) Search(ctx context.Context, query string, page, limit int) (SearchPage, error) {
	query = strings.Join(strings.Fields(query), " ")
	if utf8.RuneCountInString(query) < 2 || utf8.RuneCountInString(query) > 120 || page < 1 || page > MaximumPage || limit < 1 || limit > MaximumLimit {
		return SearchPage{}, ErrInvalidInput
	}

	cacheKey := fmt.Sprintf("%s\x00%d\x00%d", strings.ToLower(query), page, limit)
	now := time.Now()
	s.searchCacheMu.Lock()
	if cached, ok := s.searchCache[cacheKey]; ok && now.Before(cached.expiresAt) {
		s.searchCacheMu.Unlock()
		return cached.page, nil
	}
	s.searchCacheMu.Unlock()

	// Concurrently look up fast Apple Books covers so Open Library results use fast CDN images when matched.
	var appleCh chan []book.ImportedBook
	if appleSearcher, ok := s.appleProvider.(appleSearchProvider); ok {
		appleCh = make(chan []book.ImportedBook, 1)
		go func() {
			appleCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			defer cancel()
			items, err := appleSearcher.SearchCatalog(appleCtx, query, limit)
			if err != nil {
				appleCh <- nil
				return
			}
			appleCh <- items
		}()
	}

	providerResult, providerErr := s.provider.Search(ctx, query, page, limit)
	if providerErr != nil {
		localBooks, localTotal, localErr := s.repository.SearchLocal(ctx, query, page, limit)
		if localErr != nil {
			return SearchPage{}, fmt.Errorf("search local catalog after provider failure: %w", localErr)
		}
		if localTotal == 0 {
			return SearchPage{}, ErrCatalogUnavailable
		}
		return SearchPage{
			Books: localBooks, Page: page, Limit: limit, Total: localTotal,
			HasMore: page*limit < localTotal, Source: "local_catalog",
		}, nil
	}

	var appleItems []book.ImportedBook
	if appleCh != nil {
		select {
		case appleItems = <-appleCh:
		case <-time.After(150 * time.Millisecond):
		}
	}

	uniqueImports := make([]book.ImportedBook, 0, len(providerResult.Books))
	seen := make(map[string]struct{}, len(providerResult.Books))
	for _, imported := range providerResult.Books {
		if _, exists := seen[imported.OpenLibraryKey]; exists {
			continue
		}
		seen[imported.OpenLibraryKey] = struct{}{}
		if len(appleItems) > 0 {
			enrichFromAppleMatches(&imported, appleItems)
		}
		uniqueImports = append(uniqueImports, imported)
	}

	books, err := s.persistSearchSlice(ctx, uniqueImports)
	if err != nil {
		return SearchPage{}, fmt.Errorf("persist Open Library book: %w", err)
	}

	total := providerResult.Total
	if total < 0 {
		total = 0
	}
	resultPage := SearchPage{
		Books: books, Page: page, Limit: limit, Total: total,
		HasMore: page*limit < total, Source: "open_library",
	}

	s.searchCacheMu.Lock()
	if len(s.searchCache) > 200 {
		s.searchCache = make(map[string]searchCacheEntry)
	}
	s.searchCache[cacheKey] = searchCacheEntry{
		page:      resultPage,
		expiresAt: time.Now().Add(searchCacheTTL),
	}
	s.searchCacheMu.Unlock()

	return resultPage, nil
}

func (s *Service) persistSearchSlice(ctx context.Context, items []book.ImportedBook) ([]book.Book, error) {
	if len(items) == 0 {
		return []book.Book{}, nil
	}
	results := make([]book.Book, len(items))
	errs := make([]error, len(items))

	sem := make(chan struct{}, searchUpsertWorkers)
	var wg sync.WaitGroup
	for idx, item := range items {
		wg.Add(1)
		go func(i int, imp book.ImportedBook) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				errs[i] = ctx.Err()
				return
			}
			persisted, err := s.repository.Upsert(ctx, imp)
			if err != nil {
				errs[i] = err
				return
			}
			results[i] = persisted
		}(idx, item)
	}
	wg.Wait()

	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

func enrichFromAppleMatches(target *book.ImportedBook, appleItems []book.ImportedBook) {
	targetTitle := normalizeDiscoverBaseTitle(target.Title)
	if targetTitle == "" {
		return
	}
	targetAuthor := ""
	if len(target.Authors) > 0 {
		targetAuthor = strings.ToLower(strings.TrimSpace(target.Authors[0]))
	}
	for _, candidate := range appleItems {
		candTitle := normalizeDiscoverBaseTitle(candidate.Title)
		if candTitle == "" || candTitle != targetTitle {
			continue
		}
		if targetAuthor != "" && len(candidate.Authors) > 0 {
			candAuthor := strings.ToLower(strings.TrimSpace(candidate.Authors[0]))
			if !strings.Contains(candAuthor, targetAuthor) && !strings.Contains(targetAuthor, candAuthor) {
				targetParts := strings.Fields(targetAuthor)
				candParts := strings.Fields(candAuthor)
				if len(targetParts) == 0 || len(candParts) == 0 || targetParts[len(targetParts)-1] != candParts[len(candParts)-1] {
					continue
				}
			}
		}
		if candidate.CoverURL != nil && *candidate.CoverURL != "" {
			cover := *candidate.CoverURL
			target.CoverURL = &cover
		}
		if (target.Description == nil || *target.Description == "") && candidate.Description != nil && *candidate.Description != "" {
			desc := *candidate.Description
			target.Description = &desc
		}
		return
	}
}

func (s *Service) GetByID(ctx context.Context, id string) (book.Book, error) {
	if !bookIDPattern.MatchString(id) {
		return book.Book{}, ErrNotFound
	}
	result, err := s.repository.GetByID(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return book.Book{}, ErrNotFound
	}
	if err != nil {
		return book.Book{}, fmt.Errorf("get book from catalog: %w", err)
	}
	if (result.Description == nil || strings.TrimSpace(*result.Description) == "") && s.hasDescriptionProviders() && strings.TrimSpace(result.Title) != "" {
		var isbn string
		if result.ISBN13 != nil {
			isbn = *result.ISBN13
		}
		enrichCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		descRes, descErr := s.resolveDescription(enrichCtx, book.DescriptionLookup{
			Title:   result.Title,
			Authors: result.Authors,
			ISBN13:  isbn,
		})
		cancel()
		if descErr == nil && strings.TrimSpace(descRes.Description) != "" {
			desc := strings.TrimSpace(descRes.Description)
			result.Description = &desc
		}
	}
	return result, nil
}

func (s *Service) GetDescription(ctx context.Context, lookup book.DescriptionLookup) (book.DescriptionResult, error) {
	lookup.Title = strings.Join(strings.Fields(lookup.Title), " ")
	if utf8.RuneCountInString(lookup.Title) < 2 || utf8.RuneCountInString(lookup.Title) > 240 || len(lookup.Authors) > 5 {
		return book.DescriptionResult{}, ErrInvalidDescription
	}
	for index, author := range lookup.Authors {
		author = strings.Join(strings.Fields(author), " ")
		if utf8.RuneCountInString(author) == 0 || utf8.RuneCountInString(author) > 120 {
			return book.DescriptionResult{}, ErrInvalidDescription
		}
		lookup.Authors[index] = author
	}
	rawISBN := strings.TrimSpace(lookup.ISBN13)
	lookup.ISBN13 = normalizeISBN13(rawISBN)
	if rawISBN != "" && len(lookup.ISBN13) != 13 {
		return book.DescriptionResult{}, ErrInvalidDescription
	}
	if !s.hasDescriptionProviders() {
		return book.DescriptionResult{}, ErrDescriptionUnavailable
	}

	return s.resolveDescription(ctx, lookup)
}

func (s *Service) resolveDescription(ctx context.Context, lookup book.DescriptionLookup) (book.DescriptionResult, error) {
	if stored, ok := s.repository.(storedDescriptionRepository); ok {
		if existing, err := stored.FindStoredDescription(ctx, lookup); err == nil && existing != "" {
			return book.DescriptionResult{Description: existing, Source: "catalog"}, nil
		}
	}

	key := descriptionLookupKey(lookup)
	if cache, ok := s.repository.(descriptionCacheRepository); ok {
		cached, found, err := cache.GetDescriptionCache(ctx, key)
		if err != nil {
			return book.DescriptionResult{}, fmt.Errorf("get cached book description: %w", err)
		}
		if found && strings.TrimSpace(cached.Description) != "" {
			return book.DescriptionResult{Description: strings.TrimSpace(cached.Description), Source: cached.Source}, nil
		}
	}

	providers := s.allDescriptionProviders()
	anyProviderOK := false
	var lastErr error
	lastSource := "google_books"

	for _, dp := range providers {
		res, err := callDescriptionProvider(ctx, dp, lookup)
		if err != nil {
			lastErr = err
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return book.DescriptionResult{}, ctx.Err()
			}
			continue
		}
		anyProviderOK = true
		if res.Source != "" {
			lastSource = res.Source
		}
		desc := strings.TrimSpace(res.Description)
		if desc == "" {
			continue
		}
		source := res.Source
		if source == "" {
			source = "google_books"
		}
		if cache, ok := s.repository.(descriptionCacheRepository); ok {
			entry := book.DescriptionCacheEntry{
				LookupKey: key, Title: lookup.Title, Authors: lookup.Authors,
				ISBN13: lookup.ISBN13, Description: desc,
				Source: source, ExpiresAt: time.Now().Add(30 * 24 * time.Hour),
			}
			if cacheErr := cache.UpsertDescriptionCache(ctx, entry); cacheErr != nil {
				return book.DescriptionResult{}, fmt.Errorf("cache book description: %w", cacheErr)
			}
		}
		if stored, ok := s.repository.(storedDescriptionRepository); ok {
			_ = stored.BackfillDescription(ctx, lookup, desc)
		}
		return book.DescriptionResult{Description: desc, Source: source}, nil
	}

	if !anyProviderOK && lastErr != nil {
		if errors.Is(lastErr, context.DeadlineExceeded) {
			return book.DescriptionResult{}, lastErr
		}
		return book.DescriptionResult{}, fmt.Errorf("%w: %w", ErrDescriptionUnavailable, lastErr)
	}
	return book.DescriptionResult{Source: lastSource}, nil
}

func callDescriptionProvider(ctx context.Context, dp descriptionProvider, lookup book.DescriptionLookup) (book.DescriptionResult, error) {
	attemptCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	return dp.Lookup(attemptCtx, lookup)
}

func (s *Service) GetCover(ctx context.Context, lookup book.DescriptionLookup) (string, error) {
	lookup.Title = strings.Join(strings.Fields(lookup.Title), " ")
	if utf8.RuneCountInString(lookup.Title) > 240 || (lookup.ISBN13 == "" && utf8.RuneCountInString(lookup.Title) < 2) || len(lookup.Authors) > 5 {
		return "", ErrInvalidCoverLookup
	}
	for index, author := range lookup.Authors {
		author = strings.Join(strings.Fields(author), " ")
		if utf8.RuneCountInString(author) == 0 || utf8.RuneCountInString(author) > 120 {
			return "", ErrInvalidCoverLookup
		}
		lookup.Authors[index] = author
	}
	rawISBN := strings.TrimSpace(lookup.ISBN13)
	lookup.ISBN13 = normalizeISBN13(rawISBN)
	if rawISBN != "" && len(lookup.ISBN13) != 13 {
		return "", ErrInvalidCoverLookup
	}
	if s.coverProvider == nil && len(s.extraCoverProviders) == 0 {
		return "", ErrCoverUnavailable
	}

	cacheKey := descriptionLookupKey(lookup)
	now := time.Now()
	s.coverCacheMu.Lock()
	if cached, ok := s.coverCache[cacheKey]; ok && now.Before(cached.expiresAt) {
		s.coverCacheMu.Unlock()
		if cached.url == "" {
			return "", ErrCoverUnavailable
		}
		return cached.url, nil
	}
	s.coverCacheMu.Unlock()

	providers := make([]coverProvider, 0, 1+len(s.extraCoverProviders))
	if s.coverProvider != nil {
		providers = append(providers, s.coverProvider)
	}
	providers = append(providers, s.extraCoverProviders...)

	var lastErr error
	for _, cp := range providers {
		coverCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		coverURL, err := cp.LookupCover(coverCtx, lookup)
		cancel()
		if err != nil {
			lastErr = err
			if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(ctx.Err(), context.Canceled) {
				return "", ctx.Err()
			}
			continue
		}
		if trimmed := strings.TrimSpace(coverURL); trimmed != "" {
			s.cacheCover(cacheKey, trimmed, 24*time.Hour)
			return trimmed, nil
		}
	}

	if lastErr != nil && (errors.Is(lastErr, context.DeadlineExceeded) || errors.Is(lastErr, context.Canceled)) {
		return "", lastErr
	}
	s.cacheCover(cacheKey, "", 5*time.Minute)
	return "", ErrCoverUnavailable
}

func (s *Service) cacheCover(key, coverURL string, lifetime time.Duration) {
	s.coverCacheMu.Lock()
	s.coverCache[key] = coverCacheEntry{url: coverURL, expiresAt: time.Now().Add(lifetime)}
	s.coverCacheMu.Unlock()
}

func normalizeISBN13(value string) string {
	var digits strings.Builder
	for _, char := range value {
		if char >= '0' && char <= '9' {
			digits.WriteRune(char)
		} else if char != '-' && char != ' ' {
			return ""
		}
	}
	return digits.String()
}

func descriptionLookupKey(lookup book.DescriptionLookup) string {
	if lookup.ISBN13 != "" {
		return "isbn:" + lookup.ISBN13
	}
	authors := make([]string, 0, len(lookup.Authors))
	for _, author := range lookup.Authors {
		authors = append(authors, strings.ToLower(strings.Join(strings.Fields(author), " ")))
	}
	sort.Strings(authors)
	value := strings.ToLower(strings.Join(strings.Fields(lookup.Title), " ")) + "\x00" + strings.Join(authors, "\x00")
	digest := sha256.Sum256([]byte(value))
	return "title:" + hex.EncodeToString(digest[:])
}
