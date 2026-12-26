"use client";

import Link from "next/link";
import type { ReactNode } from "react";
import { BookOpen, Eye, Heart, Megaphone, Rocket, Sparkles } from "lucide-react";
import { SiteHeader } from "@/components/SiteHeader";
import { BookCover } from "@/features/books/BookCover";
import { useHomeBookSections, type HomeBookCard } from "@/features/books/homeSections";

const HOME_CONTAINER = "container mx-auto px-6 sm:px-10 lg:px-14 xl:px-24 2xl:px-[176px]";

export default function HomePage() {
  const sectionsQuery = useHomeBookSections();
  const sections = sectionsQuery.data;
  const isLoading = sectionsQuery.isPending && !sections;

  return (
    <div className="relative min-h-screen w-full bg-[#080808] text-zinc-100 font-sans antialiased selection:bg-[#7c3aed] selection:text-white overflow-x-hidden">
      {/* Ambient top gradient backdrop */}
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-x-0 top-[-62px] h-[382px] sm:h-[250px] md:h-[280px] lg:h-[562px] overflow-hidden bg-[radial-gradient(ellipse_65%_55%_at_18%_0%,rgba(124,58,237,0.24),transparent_70%),radial-gradient(ellipse_55%_45%_at_58%_0%,rgba(20,184,166,0.14),transparent_70%)]"
      />

      <SiteHeader theme="dark" containerClassName={HOME_CONTAINER} />

      <main className={`relative z-10 ${HOME_CONTAINER} pt-4 lg:pt-8 pb-20`}>
        <div className="w-full max-w-[875px] space-y-10">
          {sectionsQuery.isError && !sections ? (
            <div className="rounded-xl border border-white/10 bg-[#14171d] p-8 text-center">
              <p className="text-sm font-medium text-white">Unable to load books right now.</p>
              <p className="mt-1 text-xs text-zinc-400">
                Please check your connection and try again.
              </p>
              <button
                type="button"
                onClick={() => sectionsQuery.refetch()}
                className="mt-4 rounded-lg bg-[#7c3aed] px-4 py-2 text-xs font-semibold text-white hover:bg-[#6d28d9] transition cursor-pointer"
              >
                Retry
              </button>
            </div>
          ) : (
            <>
              {/* 1. New Releases / Talk Of The Town */}
              <HomeBookSection
                id="section-new-releases"
                title="Talk Of The Town"
                icon={<Megaphone className="h-5 w-5 text-white" strokeWidth={2.2} />}
                books={sections?.talkOfTheTown ?? []}
                skeletonCount={10}
                isLoading={isLoading}
                subtitleMode="release"
              />

              {/* 2. Editor's Pick Of The Week */}
              <HomeBookSection
                id="section-editors-pick"
                title="Editor's Pick Of The Week"
                icon={<Heart className="h-5 w-5 fill-white text-white" />}
                books={sections?.editorsPick ?? []}
                skeletonCount={5}
                isLoading={isLoading}
                exploreHref="/books?q=bestsellers"
              />

              {/* 3. Genre: Sci-Fi & Fantasy */}
              <HomeBookSection
                id="section-sci-fi"
                title="Must-Read Sci-Fi & Fantasy"
                icon={
                  <span className="flex h-6 w-6 items-center justify-center rounded-md bg-[#7c3aed]/20 text-[#a78bfa] ring-1 ring-[#7c3aed]/40">
                    <Rocket className="h-3.5 w-3.5" />
                  </span>
                }
                books={sections?.sciFiFantasy ?? []}
                skeletonCount={5}
                isLoading={isLoading}
                exploreHref="/books?q=science+fiction"
              />

              {/* 4. Genre: Mystery & Thriller */}
              <HomeBookSection
                id="section-mystery"
                title="Gripping Mystery & Thriller"
                icon={
                  <span className="flex h-6 w-6 items-center justify-center rounded-md bg-rose-500/20 text-rose-400 ring-1 ring-rose-500/40">
                    <Eye className="h-3.5 w-3.5" />
                  </span>
                }
                books={sections?.mysteryThriller ?? []}
                skeletonCount={5}
                isLoading={isLoading}
                exploreHref="/books?q=mystery"
              />

              {/* 5. Genre: Literary & Historical Fiction */}
              <HomeBookSection
                id="section-literary"
                title="Acclaimed Literary Fiction"
                icon={
                  <span className="flex h-6 w-6 items-center justify-center rounded-md bg-sky-500/20 text-sky-400 ring-1 ring-sky-500/40">
                    <BookOpen className="h-3.5 w-3.5" />
                  </span>
                }
                books={sections?.literaryFiction ?? []}
                skeletonCount={5}
                isLoading={isLoading}
                exploreHref="/books?q=historical+fiction"
              />

              {/* 6. Genre: Popular Romance */}
              <HomeBookSection
                id="section-romance"
                title="Trending Romance & Fiction"
                icon={
                  <span className="flex h-6 w-6 items-center justify-center rounded-md bg-amber-500/20 text-amber-400 ring-1 ring-amber-500/40">
                    <Sparkles className="h-3.5 w-3.5" />
                  </span>
                }
                books={sections?.romanceClassics ?? []}
                skeletonCount={5}
                isLoading={isLoading}
                exploreHref="/books?q=romance"
              />
            </>
          )}
        </div>
      </main>

      {/* Clean Dark Footer */}
      <footer className="bg-[#080808] pb-10 text-xs text-zinc-400">
        <div className={HOME_CONTAINER}>
          <div className="border-t border-white/10 pt-6 flex flex-col sm:flex-row items-center justify-between gap-4">
            <p className="text-zinc-400">
              &copy; {new Date().getFullYear()} Scripd. All rights reserved.
            </p>
            <div className="flex flex-wrap items-center justify-center gap-5 sm:gap-7 text-zinc-400">
              <Link href="/books" className="hover:text-white transition">
                About Us
              </Link>
              <Link href="/library" className="hover:text-white transition">
                My Library
              </Link>
              <Link href="/feed" className="hover:text-white transition">
                Privacy Policy
              </Link>
              <Link href="/books" className="hover:text-white transition">
                Terms of Service
              </Link>
              <a
                href="https://openlibrary.org"
                target="_blank"
                rel="noopener noreferrer"
                className="hover:text-white transition"
              >
                Contact Us
              </a>
            </div>
          </div>
        </div>
      </footer>
    </div>
  );
}

function HomeBookSection({
  id,
  title,
  icon,
  books,
  skeletonCount = 5,
  isLoading = false,
  exploreHref,
  subtitleMode = "author",
}: {
  id: string;
  title: string;
  icon: ReactNode;
  books: HomeBookCard[];
  skeletonCount?: number;
  isLoading?: boolean;
  exploreHref?: string;
  subtitleMode?: "release" | "author";
}) {
  if (!isLoading && books.length === 0) {
    return null;
  }

  return (
    <section aria-labelledby={id}>
      <div className="mb-3 sm:mb-5 flex items-center justify-between gap-4">
        <h2
          id={id}
          className="flex items-center gap-2.5 text-lg sm:text-xl font-bold tracking-tight text-white"
        >
          {icon}
          <span>{title}</span>
        </h2>
        {exploreHref && (
          <Link
            href={exploreHref}
            className="text-xs font-semibold text-zinc-400 hover:text-white transition shrink-0"
          >
            Explore &rarr;
          </Link>
        )}
      </div>

      <div className="-mx-2 grid grid-cols-2 gap-2 sm:grid-cols-3 md:grid-cols-4 xl:grid-cols-5">
        {isLoading
          ? Array.from({ length: skeletonCount }).map((_, idx) => (
              <div key={idx} className="flex flex-col gap-2 p-2">
                <div className="aspect-[2/3] w-full rounded-md bg-white/[0.06] animate-pulse" />
                <div className="h-4 w-4/5 rounded bg-white/[0.06] animate-pulse" />
                <div className="h-3 w-1/2 rounded bg-white/[0.04] animate-pulse" />
              </div>
            ))
          : books.map((book) => {
              const subtitle =
                subtitleMode === "release"
                  ? book.badgeText || (book.year ? `Book · ${book.year}` : "New Release")
                  : book.year
                    ? `${book.author} · ${book.year}`
                    : book.author;

              return (
                <article key={book.id} className="group min-w-0">
                  <Link
                    href={`/books/${book.id}`}
                    className="flex h-full w-full flex-col items-start gap-2 sm:gap-1.5 rounded-lg bg-transparent p-2 transition duration-200 hover:bg-[#171717]"
                  >
                    <div className="relative aspect-[2/3] w-full overflow-hidden rounded-md bg-[#14171d] shadow-lg">
                      <BookCover
                        title={book.title}
                        coverURL={book.coverURL}
                        isbn13={book.isbn13}
                        authors={[book.author]}
                        className="h-full w-full rounded-md bg-[#14171d] shadow-none"
                      />
                    </div>
                    <div className="w-full px-0.5">
                      <h3 className="truncate font-['Inter',sans-serif] text-[14px] font-medium leading-[20px] text-[rgb(226,226,226)] transition group-hover:text-purple-400">
                        {book.title}
                      </h3>
                      <p className="mt-0.5 truncate text-[11px] text-zinc-400">{subtitle}</p>
                    </div>
                  </Link>
                </article>
              );
            })}
      </div>
    </section>
  );
}
