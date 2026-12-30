package service

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/scripd-app/scripd/internal/book"
)

const (
	discoverCacheTTL      = 6 * time.Hour
	discoverUpsertWorkers = 5
)

var (
	discoverParensPattern = regexp.MustCompile(`\s*\([^)]*\)\s*`)
	discoverNonAlnum      = regexp.MustCompile(`[^a-z0-9]+`)
)

// Discover returns cached, deduplicated book shelves built from Apple Books, Google Books, and Open Library.
func (s *Service) Discover(ctx context.Context) (book.DiscoverSections, error) {
	now := time.Now()
	s.discoverCacheMu.Lock()
	if s.discoverCache != nil && now.Before(s.discoverCache.expiresAt) {
		cached := s.discoverCache.sections
		s.discoverCacheMu.Unlock()
		return cached, nil
	}
	s.discoverCacheMu.Unlock()

	s.discoverFetchMu.Lock()
	defer s.discoverFetchMu.Unlock()

	now = time.Now()
	s.discoverCacheMu.Lock()
	if s.discoverCache != nil && now.Before(s.discoverCache.expiresAt) {
		cached := s.discoverCache.sections
		s.discoverCacheMu.Unlock()
		return cached, nil
	}
	s.discoverCacheMu.Unlock()

	pools := s.fetchDiscoverPools(ctx)
	currentYear := time.Now().Year()

	used := newDiscoverDeduper()

	// 1. Talk Of The Town: prioritize current-year (e.g. 2026) releases, then recent 2024-2025 hits.
	appleCurrent := filterRecentBooks(pools.applePaid, currentYear, currentYear)
	applePrevious := filterRecentBooks(pools.applePaid, currentYear-2, currentYear-1)
	googleCurrent := filterRecentBooks(pools.googleNewest, currentYear, currentYear)
	googlePrevious := filterRecentBooks(pools.googleNewest, currentYear-2, currentYear-1)

	currentCombined := interleaveImported(appleCurrent, interleaveImported(googleCurrent, pools.openLibCurrentYear))
	previousCombined := interleaveImported(applePrevious, interleaveImported(googlePrevious, pools.openLibRecent))

	talkCandidates := make([]book.ImportedBook, 0, len(currentCombined)+len(previousCombined)+len(pools.applePaid))
	talkCandidates = append(talkCandidates, currentCombined...)
	talkCandidates = append(talkCandidates, previousCombined...)
	talkCandidates = append(talkCandidates, pools.applePaid...)
	talkRaw := used.take(talkCandidates, 10)

	// 2. Editor's Pick Of The Week: fresh chart hits + Google bestsellers + Open Library recent bestsellers.
	editorsCandidates := make([]book.ImportedBook, 0, len(pools.applePaid)+len(pools.googleEditors)+len(pools.openLibBestsellers)+len(pools.appleFree))
	editorsCandidates = append(editorsCandidates, interleaveImported(pools.applePaid, pools.googleEditors)...)
	editorsCandidates = append(editorsCandidates, pools.openLibBestsellers...)
	editorsCandidates = append(editorsCandidates, pools.appleFree...)
	editorsRaw := used.take(editorsCandidates, 5)

	// 3-6. Genre Shelves: blend recent Apple genre hits + Google Books (recent first) + Open Library (recent first).
	appleAll := append(append([]book.ImportedBook{}, pools.applePaid...), pools.appleFree...)

	sciFiRaw := used.take(buildGenreCandidates(appleAll, pools.googleGenres[0], pools.olRecentGenres[0], pools.olBroadGenres[0], currentYear, "sci-fi", "science fiction", "fantasy"), 5)
	mysteryRaw := used.take(buildGenreCandidates(appleAll, pools.googleGenres[1], pools.olRecentGenres[1], pools.olBroadGenres[1], currentYear, "myster", "thriller", "suspense", "crime"), 5)
	literaryRaw := used.take(buildGenreCandidates(appleAll, pools.googleGenres[2], pools.olRecentGenres[2], pools.olBroadGenres[2], currentYear, "fiction & literature", "literary", "historical"), 5)
	romanceRaw := used.take(buildGenreCandidates(appleAll, pools.googleGenres[3], pools.olRecentGenres[3], pools.olBroadGenres[3], currentYear, "romance"), 5)

	s.enrichDiscoverDescriptions(ctx, talkRaw, editorsRaw, sciFiRaw, mysteryRaw, literaryRaw, romanceRaw)

	sections := book.DiscoverSections{
		TalkOfTheTown:   s.persistDiscoverSlice(ctx, talkRaw),
		EditorsPick:     s.persistDiscoverSlice(ctx, editorsRaw),
		SciFiFantasy:    s.persistDiscoverSlice(ctx, sciFiRaw),
		MysteryThriller: s.persistDiscoverSlice(ctx, mysteryRaw),
		LiteraryFiction: s.persistDiscoverSlice(ctx, literaryRaw),
		RomanceClassics: s.persistDiscoverSlice(ctx, romanceRaw),
	}

	totalBooks := len(sections.TalkOfTheTown) + len(sections.EditorsPick) + len(sections.SciFiFantasy) +
		len(sections.MysteryThriller) + len(sections.LiteraryFiction) + len(sections.RomanceClassics)
	if totalBooks == 0 {
		return book.DiscoverSections{}, ErrCatalogUnavailable
	}

	cacheLife := discoverCacheTTL
	if len(sections.TalkOfTheTown) < 5 {
		cacheLife = 5 * time.Minute
	}
	s.discoverCacheMu.Lock()
	s.discoverCache = &discoverCacheEntry{
		sections:  sections,
		expiresAt: time.Now().Add(cacheLife),
	}
	s.discoverCacheMu.Unlock()

	return sections, nil
}

type discoverPools struct {
	applePaid          []book.ImportedBook
	appleFree          []book.ImportedBook
	googleNewest       []book.ImportedBook
	googleEditors      []book.ImportedBook
	googleGenres       [4][]book.ImportedBook
	openLibCurrentYear []book.ImportedBook
	openLibRecent      []book.ImportedBook
	openLibBestsellers []book.ImportedBook
	olRecentGenres     [4][]book.ImportedBook
	olBroadGenres      [4][]book.ImportedBook
}

type discoverGenreSpec struct {
	googleQuery string
	olSubject   string
}

var discoverGenres = [4]discoverGenreSpec{
	{googleQuery: `subject:"science fiction" OR subject:fantasy`, olSubject: "(subject:science_fiction OR subject:fantasy)"},
	{googleQuery: "subject:mystery OR subject:thriller", olSubject: "(subject:mystery OR subject:thriller)"},
	{googleQuery: `subject:"historical fiction" OR subject:"literary"`, olSubject: "(subject:historical_fiction OR subject:literary_fiction)"},
	{googleQuery: "subject:romance", olSubject: "subject:romance"},
}

func (s *Service) fetchDiscoverPools(ctx context.Context) discoverPools {
	var pools discoverPools
	var wg sync.WaitGroup

	fetchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	run := func(fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn()
		}()
	}

	currentYear := time.Now().Year()

	if s.appleProvider != nil {
		run(func() {
			if items, err := s.appleProvider.FetchChart(fetchCtx, "top-paid", 50); err == nil {
				pools.applePaid = items
			}
		})
		run(func() {
			if items, err := s.appleProvider.FetchChart(fetchCtx, "top-free", 25); err == nil {
				pools.appleFree = items
			}
		})
	}

	if s.googleCatalog != nil {
		run(func() {
			if items, err := s.googleCatalog.SearchCatalog(fetchCtx, "subject:fiction", "newest", 25); err == nil {
				pools.googleNewest = items
			}
		})
		run(func() {
			if items, err := s.googleCatalog.SearchCatalog(fetchCtx, "subject:fiction bestseller", "relevance", 20); err == nil {
				pools.googleEditors = items
			}
		})
		for i, spec := range discoverGenres {
			run(func() {
				if items, err := s.googleCatalog.SearchCatalog(fetchCtx, spec.googleQuery, "newest", 20); err == nil {
					pools.googleGenres[i] = items
				}
			})
		}
	}

	if s.provider != nil {
		currentYearQuery := fmt.Sprintf("first_publish_year:%d language:eng", currentYear)
		recentQuery := fmt.Sprintf("first_publish_year:[%d TO %d] language:eng", currentYear-2, currentYear-1)
		recentBestsellerQuery := fmt.Sprintf("subject:bestsellers first_publish_year:[%d TO %d] language:eng", currentYear-3, currentYear)

		run(func() { pools.openLibCurrentYear = s.searchOpenLibSorted(fetchCtx, currentYearQuery, 25) })
		run(func() { pools.openLibRecent = s.searchOpenLibSorted(fetchCtx, recentQuery, 25) })
		run(func() {
			recentBS := s.searchOpenLibSorted(fetchCtx, recentBestsellerQuery, 20)
			broadBS := s.searchOpenLibSorted(fetchCtx, "subject:bestsellers language:eng", 20)
			pools.openLibBestsellers = make([]book.ImportedBook, 0, len(recentBS)+len(broadBS))
			pools.openLibBestsellers = append(pools.openLibBestsellers, recentBS...)
			pools.openLibBestsellers = append(pools.openLibBestsellers, broadBS...)
		})

		for i, spec := range discoverGenres {
			recentSubjectQuery := fmt.Sprintf("%s first_publish_year:[%d TO %d] language:eng", spec.olSubject, currentYear-3, currentYear)
			broadSubjectQuery := fmt.Sprintf("%s language:eng", spec.olSubject)
			run(func() { pools.olRecentGenres[i] = s.searchOpenLibSorted(fetchCtx, recentSubjectQuery, 25) })
			run(func() { pools.olBroadGenres[i] = s.searchOpenLibSorted(fetchCtx, broadSubjectQuery, 25) })
		}
	}

	wg.Wait()
	return pools
}

func (s *Service) searchOpenLibSorted(ctx context.Context, query string, limit int) []book.ImportedBook {
	var res book.ProviderSearch
	var err error
	if sp, ok := s.provider.(sortedProvider); ok {
		res, err = sp.SearchWithSort(ctx, query, "readinglog", 1, limit)
	} else {
		res, err = s.provider.Search(ctx, query, 1, limit)
	}
	if err != nil {
		return nil
	}
	return res.Books
}

func (s *Service) persistDiscoverSlice(ctx context.Context, items []book.ImportedBook) []book.Book {
	if len(items) == 0 {
		return []book.Book{}
	}

	results := make([]book.Book, len(items))
	persisted := make([]bool, len(items))

	sem := make(chan struct{}, discoverUpsertWorkers)
	var wg sync.WaitGroup

	for idx, item := range items {
		wg.Add(1)
		go func(i int, imp book.ImportedBook) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			saved, err := s.repository.Upsert(ctx, imp)
			if err != nil {
				return
			}
			results[i] = saved
			persisted[i] = true
		}(idx, item)
	}
	wg.Wait()

	out := make([]book.Book, 0, len(items))
	for i, ok := range persisted {
		if ok {
			out = append(out, results[i])
		}
	}
	return out
}

func (s *Service) enrichDiscoverDescriptions(ctx context.Context, slicesBySection ...[]book.ImportedBook) {
	if !s.hasDescriptionProviders() {
		return
	}
	var targets []*book.ImportedBook
	for _, section := range slicesBySection {
		for idx := range section {
			item := &section[idx]
			if item.Description == nil || strings.TrimSpace(*item.Description) == "" {
				targets = append(targets, item)
			}
		}
	}
	if len(targets) == 0 {
		return
	}

	enrichCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	sem := make(chan struct{}, discoverUpsertWorkers)
	var wg sync.WaitGroup
	for _, target := range targets {
		wg.Add(1)
		go func(imp *book.ImportedBook) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-enrichCtx.Done():
				return
			}
			var isbn string
			if imp.ISBN13 != nil {
				isbn = normalizeISBN13(*imp.ISBN13)
			}
			authors := imp.Authors
			if len(authors) > 5 {
				authors = authors[:5]
			}
			res, err := s.resolveDescription(enrichCtx, book.DescriptionLookup{
				Title:   imp.Title,
				Authors: authors,
				ISBN13:  isbn,
			})
			if err != nil {
				return
			}
			if desc := strings.TrimSpace(res.Description); desc != "" {
				imp.Description = &desc
			}
		}(target)
	}
	wg.Wait()
}

func buildGenreCandidates(
	appleAll, googleItems, olRecent, olBroad []book.ImportedBook,
	currentYear int,
	genreKeywords ...string,
) []book.ImportedBook {
	appleMatched := filterBooksByGenreKeywords(appleAll, genreKeywords...)
	googleSorted := sortRecentFirst(googleItems, currentYear)

	candidates := interleaveImported(appleMatched, interleaveImported(googleSorted, olRecent))
	candidates = append(candidates, olBroad...)
	return candidates
}

func filterBooksByGenreKeywords(items []book.ImportedBook, keywords ...string) []book.ImportedBook {
	out := make([]book.ImportedBook, 0, len(items))
	for _, item := range items {
		matched := false
		for _, g := range item.Genres {
			lower := strings.ToLower(g)
			for _, kw := range keywords {
				if strings.Contains(lower, kw) {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if matched {
			out = append(out, item)
		}
	}
	return out
}

func sortRecentFirst(items []book.ImportedBook, currentYear int) []book.ImportedBook {
	out := slices.Clone(items)
	slices.SortStableFunc(out, func(a, b book.ImportedBook) int {
		ay := 0
		if a.PublishedYear != nil && *a.PublishedYear <= currentYear {
			ay = *a.PublishedYear
		}
		by := 0
		if b.PublishedYear != nil && *b.PublishedYear <= currentYear {
			by = *b.PublishedYear
		}
		return by - ay
	})
	return out
}

type discoverDeduper struct {
	ids        map[string]struct{}
	titles     map[string]struct{}
	baseAuthor map[string]struct{}
}

func newDiscoverDeduper() *discoverDeduper {
	return &discoverDeduper{
		ids:        make(map[string]struct{}),
		titles:     make(map[string]struct{}),
		baseAuthor: make(map[string]struct{}),
	}
}

func (d *discoverDeduper) take(candidates []book.ImportedBook, limit int) []book.ImportedBook {
	selected := make([]book.ImportedBook, 0, limit)
	for _, item := range candidates {
		if len(selected) >= limit {
			break
		}
		if !isValidDiscoverCandidate(item) {
			continue
		}
		titleKey := normalizeDiscoverTitle(item.Title)
		baseKey := normalizeDiscoverBaseTitle(item.Title) + "::" + strings.ToLower(item.Authors[0])
		if _, exists := d.titles[titleKey]; exists {
			continue
		}
		if _, exists := d.baseAuthor[baseKey]; exists {
			continue
		}
		if item.OpenLibraryKey != "" {
			if _, exists := d.ids[strings.ToLower(item.OpenLibraryKey)]; exists {
				continue
			}
		}

		d.titles[titleKey] = struct{}{}
		d.baseAuthor[baseKey] = struct{}{}
		if item.OpenLibraryKey != "" {
			d.ids[strings.ToLower(item.OpenLibraryKey)] = struct{}{}
		}
		selected = append(selected, item)
	}
	return selected
}

func isValidDiscoverCandidate(item book.ImportedBook) bool {
	title := strings.TrimSpace(item.Title)
	if title == "" || utf8.RuneCountInString(title) > 90 || len(item.Authors) == 0 || strings.TrimSpace(item.Authors[0]) == "" {
		return false
	}
	if item.CoverURL == nil || strings.TrimSpace(*item.CoverURL) == "" {
		return false
	}
	return true
}

func filterRecentBooks(items []book.ImportedBook, minYear, maxYear int) []book.ImportedBook {
	out := make([]book.ImportedBook, 0, len(items))
	for _, item := range items {
		if item.PublishedYear != nil && *item.PublishedYear >= minYear && *item.PublishedYear <= maxYear {
			out = append(out, item)
		}
	}
	return out
}

func interleaveImported(primary, secondary []book.ImportedBook) []book.ImportedBook {
	out := make([]book.ImportedBook, 0, len(primary)+len(secondary))
	maxLen := max(len(primary), len(secondary))
	for i := range maxLen {
		if i < len(primary) {
			out = append(out, primary[i])
		}
		if i < len(secondary) {
			out = append(out, secondary[i])
		}
	}
	return out
}

func normalizeDiscoverTitle(title string) string {
	clean := discoverParensPattern.ReplaceAllString(strings.ToLower(title), " ")
	return strings.TrimSpace(discoverNonAlnum.ReplaceAllString(clean, " "))
}

func normalizeDiscoverBaseTitle(title string) string {
	for _, sep := range []string{":", "–", "—"} {
		if idx := strings.Index(title, sep); idx > 0 {
			title = title[:idx]
			break
		}
	}
	return normalizeDiscoverTitle(title)
}
