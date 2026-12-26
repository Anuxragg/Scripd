"use client";

import { useQuery } from "@tanstack/react-query";
import { discoverBooks, FAMOUS_BOOKS_CATALOG, type Book } from "@/features/books/api";
import { KNOWN_BOOKS } from "@/features/books/catalog";

export interface HomeBookCard {
  id: string;
  title: string;
  author: string;
  year?: number;
  coverURL?: string;
  isbn13?: string;
  badgeText?: string;
}

export interface HomeSectionsData {
  talkOfTheTown: HomeBookCard[];
  editorsPick: HomeBookCard[];
  sciFiFantasy: HomeBookCard[];
  mysteryThriller: HomeBookCard[];
  literaryFiction: HomeBookCard[];
  romanceClassics: HomeBookCard[];
}

export type GenreFilterKey =
  | "all"
  | "new-releases"
  | "editors-pick"
  | "sci-fi-fantasy"
  | "mystery-thriller"
  | "literary-fiction"
  | "romance-classics";

function catalogBookToCard(id: string): HomeBookCard | null {
  const known = KNOWN_BOOKS[id];
  if (known) {
    return {
      id: known.id,
      title: known.title,
      author: known.authors[0] ?? "Unknown Author",
      year: known.year,
      coverURL: known.coverURL,
      isbn13: known.isbn13,
    };
  }
  const famous = FAMOUS_BOOKS_CATALOG.find((b) => b.id === id);
  if (famous) {
    return {
      id: famous.id,
      title: famous.title,
      author: famous.authors[0] ?? "Unknown Author",
      year: famous.published_year,
      coverURL: famous.cover_url,
      isbn13: famous.isbn13,
    };
  }
  return null;
}

function fromFamousIds(ids: string[]): HomeBookCard[] {
  return ids.map(catalogBookToCard).filter((item): item is HomeBookCard => item !== null);
}

const ALL_CURATED_FALLBACK: HomeBookCard[] = fromFamousIds([
  "tomorrow-tomorrow",
  "klara-and-the-sun",
  "pachinko",
  "the-help",
  "secret-history",
  "norwegian-wood",
  "OL893415W",
  "OL262758W",
  "OL1168083W",
  "OL103123W",
  "OL82563W",
  "OL1184W",
  "OL66554W",
  "OL14959146W",
  "OL468516W",
  "OL1168007W",
]);

interface OpenLibrarySearchDoc {
  key?: unknown;
  title?: unknown;
  author_name?: unknown;
  first_publish_year?: unknown;
  cover_i?: unknown;
  isbn?: unknown;
}

function normalizeWorkId(id: string): string {
  return id
    .trim()
    .replace(/^\/?(works|books)\//i, "")
    .toLowerCase();
}

function normalizeTitleKey(title: string): string {
  return title
    .toLowerCase()
    .replace(/\s*\([^)]*\)\s*/g, " ")
    .replace(/[^a-z0-9]+/g, " ")
    .trim();
}

function normalizeBaseTitleKey(title: string): string {
  const beforeColon = title.split(/[:–—]/)[0] ?? title;
  return normalizeTitleKey(beforeColon);
}

async function fetchOpenLibraryCandidates(query: string, limit: number): Promise<HomeBookCard[]> {
  const url = `https://openlibrary.org/search.json?${query}&limit=${limit}&fields=key,title,author_name,first_publish_year,cover_i,isbn`;
  const res = await fetch(url);
  if (!res.ok) {
    throw new Error("Open Library request failed");
  }
  const data = (await res.json()) as { docs?: OpenLibrarySearchDoc[] };
  const docs = Array.isArray(data.docs) ? data.docs : [];

  const localSeenTitles = new Set<string>();
  const cards: HomeBookCard[] = [];

  for (const doc of docs) {
    if (typeof doc.title !== "string" || typeof doc.cover_i !== "number" || doc.cover_i <= 0) {
      continue;
    }
    const cleanTitle = doc.title.trim();
    if (!cleanTitle || cleanTitle.length > 90) {
      continue;
    }
    const titleKey = normalizeTitleKey(cleanTitle);
    if (!titleKey || localSeenTitles.has(titleKey)) {
      continue;
    }

    const rawKey = typeof doc.key === "string" ? doc.key : "";
    const id = rawKey.replace(/^\/works\//, "").trim();
    if (!id) continue;

    const authors = Array.isArray(doc.author_name) ? (doc.author_name as string[]) : [];
    const author = authors[0]?.trim();
    if (!author) continue;

    localSeenTitles.add(titleKey);
    const isbns = Array.isArray(doc.isbn) ? (doc.isbn as string[]) : [];
    const year = typeof doc.first_publish_year === "number" ? doc.first_publish_year : undefined;

    cards.push({
      id,
      title: cleanTitle,
      author,
      year,
      coverURL: `https://covers.openlibrary.org/b/id/${doc.cover_i}-L.jpg`,
      isbn13: isbns.find((v) => typeof v === "string" && /^\d{13}$/.test(v)),
    });
  }

  return cards;
}

function isUniqueBook(
  book: HomeBookCard,
  usedIds: Set<string>,
  usedTitles: Set<string>,
  usedBaseAuthorPairs: Set<string>,
): boolean {
  const workKey = normalizeWorkId(book.id);
  const titleKey = normalizeTitleKey(book.title);
  const basePairKey = `${normalizeBaseTitleKey(book.title)}::${book.author.toLowerCase().trim()}`;
  return (
    !usedIds.has(workKey) && !usedTitles.has(titleKey) && !usedBaseAuthorPairs.has(basePairKey)
  );
}

function markBookUsed(
  book: HomeBookCard,
  usedIds: Set<string>,
  usedTitles: Set<string>,
  usedBaseAuthorPairs: Set<string>,
): void {
  usedIds.add(normalizeWorkId(book.id));
  usedTitles.add(normalizeTitleKey(book.title));
  usedBaseAuthorPairs.add(
    `${normalizeBaseTitleKey(book.title)}::${book.author.toLowerCase().trim()}`,
  );
}

function allocateUniqueBooks(
  primaryPool: HomeBookCard[],
  secondaryPool: HomeBookCard[],
  count: number,
  usedIds: Set<string>,
  usedTitles: Set<string>,
  usedBaseAuthorPairs: Set<string>,
  mapBook?: (book: HomeBookCard) => HomeBookCard,
): HomeBookCard[] {
  const selected: HomeBookCard[] = [];

  for (const pool of [primaryPool, secondaryPool]) {
    for (const candidate of pool) {
      if (selected.length >= count) break;
      if (!isUniqueBook(candidate, usedIds, usedTitles, usedBaseAuthorPairs)) {
        continue;
      }
      markBookUsed(candidate, usedIds, usedTitles, usedBaseAuthorPairs);
      selected.push(mapBook ? mapBook(candidate) : candidate);
    }
    if (selected.length >= count) break;
  }

  return selected;
}

async function safeFetchCandidates(query: string, limit: number): Promise<HomeBookCard[]> {
  try {
    return await fetchOpenLibraryCandidates(query, limit);
  } catch {
    return [];
  }
}

function apiBookToCard(book: Book, badgeText?: string): HomeBookCard {
  return {
    id: book.id,
    title: book.title,
    author: book.authors[0] ?? "Unknown Author",
    year: book.published_year,
    coverURL: book.cover_url,
    isbn13: book.isbn13,
    badgeText,
  };
}

export function useHomeBookSections() {
  const currentYear = new Date().getFullYear();

  return useQuery<HomeSectionsData>({
    queryKey: ["home", "sections", "v2", currentYear],
    queryFn: async () => {
      // 1. Prefer backend discover endpoint (Apple Books Top Paid/Free + Google Books + Open Library, cached & deduplicated)
      try {
        const backend = await discoverBooks();
        const total =
          backend.talk_of_the_town.length +
          backend.editors_pick.length +
          backend.sci_fi_fantasy.length +
          backend.mystery_thriller.length +
          backend.literary_fiction.length +
          backend.romance_classics.length;

        if (total >= 10) {
          return {
            talkOfTheTown: backend.talk_of_the_town.map((b) =>
              apiBookToCard(b, b.published_year ? `Trending · ${b.published_year}` : "Trending"),
            ),
            editorsPick: backend.editors_pick.map((b) => apiBookToCard(b)),
            sciFiFantasy: backend.sci_fi_fantasy.map((b) => apiBookToCard(b)),
            mysteryThriller: backend.mystery_thriller.map((b) => apiBookToCard(b)),
            literaryFiction: backend.literary_fiction.map((b) => apiBookToCard(b)),
            romanceClassics: backend.romance_classics.map((b) => apiBookToCard(b)),
          };
        }
      } catch {
        // Fall through to direct Open Library discovery when backend is unreachable
      }

      // 2. Fallback: direct Open Library client discovery prioritizing recent releases across ALL sections
      const recentWindow = `first_publish_year:[${currentYear - 3} TO ${currentYear}]`;
      const [
        newestCurrent,
        widerRecent,
        editorsRecent,
        editorsBroad,
        sciFiRecent,
        sciFiBroad,
        mysteryRecent,
        mysteryBroad,
        literaryRecent,
        literaryBroad,
        romanceRecent,
        romanceBroad,
      ] = await Promise.all([
        safeFetchCandidates(
          `q=${encodeURIComponent(`first_publish_year:${currentYear} language:eng`)}&sort=readinglog`,
          30,
        ),
        safeFetchCandidates(
          `q=${encodeURIComponent(`first_publish_year:[${currentYear - 2} TO ${currentYear - 1}] language:eng`)}&sort=readinglog`,
          30,
        ),
        safeFetchCandidates(
          `q=${encodeURIComponent(`subject:bestsellers ${recentWindow} language:eng`)}&sort=readinglog`,
          25,
        ),
        safeFetchCandidates(
          `q=${encodeURIComponent("subject:bestsellers language:eng")}&sort=readinglog`,
          25,
        ),
        safeFetchCandidates(
          `q=${encodeURIComponent(`(subject:science_fiction OR subject:fantasy) ${recentWindow} language:eng`)}&sort=readinglog`,
          25,
        ),
        safeFetchCandidates(
          `q=${encodeURIComponent("subject:science_fiction language:eng")}&sort=readinglog`,
          25,
        ),
        safeFetchCandidates(
          `q=${encodeURIComponent(`(subject:mystery OR subject:thriller) ${recentWindow} language:eng`)}&sort=readinglog`,
          25,
        ),
        safeFetchCandidates(
          `q=${encodeURIComponent("subject:(mystery OR thriller) language:eng")}&sort=readinglog`,
          25,
        ),
        safeFetchCandidates(
          `q=${encodeURIComponent(`(subject:historical_fiction OR subject:literary_fiction) ${recentWindow} language:eng`)}&sort=readinglog`,
          25,
        ),
        safeFetchCandidates(
          `q=${encodeURIComponent("subject:historical_fiction language:eng")}&sort=readinglog`,
          25,
        ),
        safeFetchCandidates(
          `q=${encodeURIComponent(`subject:romance ${recentWindow} language:eng`)}&sort=readinglog`,
          25,
        ),
        safeFetchCandidates(
          `q=${encodeURIComponent("subject:romance language:eng")}&sort=readinglog`,
          25,
        ),
      ]);

      // Prefer currentYear (2026) books first, then fallback to previous recent years
      const currentYearItems = newestCurrent.filter((item) => item.year === currentYear);
      const olderRecentItems = [...newestCurrent, ...widerRecent].filter(
        (item) => !item.year || (item.year >= currentYear - 2 && item.year < currentYear),
      );
      const combinedRecent = [...currentYearItems, ...olderRecentItems];

      const usedIds = new Set<string>();
      const usedTitles = new Set<string>();
      const usedBaseAuthorPairs = new Set<string>();

      const talkOfTheTown = allocateUniqueBooks(
        combinedRecent,
        ALL_CURATED_FALLBACK,
        10,
        usedIds,
        usedTitles,
        usedBaseAuthorPairs,
        (item) => ({
          ...item,
          badgeText: item.year ? `New Release · ${item.year}` : "New Release",
        }),
      );

      const editorsPick = allocateUniqueBooks(
        [...editorsRecent, ...editorsBroad],
        ALL_CURATED_FALLBACK,
        5,
        usedIds,
        usedTitles,
        usedBaseAuthorPairs,
      );

      const sciFiFantasy = allocateUniqueBooks(
        [...sciFiRecent, ...sciFiBroad],
        ALL_CURATED_FALLBACK,
        5,
        usedIds,
        usedTitles,
        usedBaseAuthorPairs,
      );

      const mysteryThriller = allocateUniqueBooks(
        [...mysteryRecent, ...mysteryBroad],
        ALL_CURATED_FALLBACK,
        5,
        usedIds,
        usedTitles,
        usedBaseAuthorPairs,
      );

      const literaryFiction = allocateUniqueBooks(
        [...literaryRecent, ...literaryBroad],
        ALL_CURATED_FALLBACK,
        5,
        usedIds,
        usedTitles,
        usedBaseAuthorPairs,
      );

      const romanceClassics = allocateUniqueBooks(
        [...romanceRecent, ...romanceBroad],
        ALL_CURATED_FALLBACK,
        5,
        usedIds,
        usedTitles,
        usedBaseAuthorPairs,
      );

      return {
        talkOfTheTown,
        editorsPick,
        sciFiFantasy,
        mysteryThriller,
        literaryFiction,
        romanceClassics,
      };
    },
    staleTime: 15 * 60_000,
    refetchOnWindowFocus: false,
    retry: 1,
  });
}

export function toCatalogBook(card: HomeBookCard): Book {
  return {
    id: card.id,
    open_library_key: `/works/${card.id}`,
    isbn13: card.isbn13,
    title: card.title,
    authors: [card.author],
    cover_url: card.coverURL,
    published_year: card.year,
    open_library_url: `https://openlibrary.org/works/${card.id}`,
    metadata_synced_at: "2026-01-01T00:00:00Z",
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
  };
}
