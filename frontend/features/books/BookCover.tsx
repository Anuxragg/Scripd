"use client";

import Image from "next/image";
import { useEffect, useMemo, useRef, useState } from "react";
import { getBookCoverByISBN } from "@/features/books/api";

export function BookCover({
  title,
  coverURL,
  isbn13,
  authors = [],
  className = "",
  size = "card",
}: {
  title: string;
  coverURL?: string;
  isbn13?: string;
  authors?: string[];
  className?: string;
  size?: "card" | "detail";
}) {
  const [fallback, setFallback] = useState<{ sourceKey: string; url?: string }>();
  const [resolvingFallback, setResolvingFallback] = useState(false);
  const [loadedURL, setLoadedURL] = useState<string>("");
  const lookupISBN = normalizeISBN13(isbn13) || (coverURL ? extractISBN13(coverURL) : undefined);
  const authorKey = authors
    .filter((author) => author.trim() && !/^(unknown author|author unknown)$/i.test(author.trim()))
    .slice(0, 5)
    .map((author) => author.trim())
    .join("\u0000");
  const cleanAuthors = useMemo(() => (authorKey ? authorKey.split("\u0000") : []), [authorKey]);
  const lookupKey = `${size}:${coverURL || `missing:${lookupISBN || ""}:${title}:${authorKey}`}`;
  const preferredCoverURL = optimizeBookCoverURL(coverURL, size);
  const activeFallback = fallback?.sourceKey === lookupKey ? fallback : undefined;
  const displayedURL = activeFallback ? activeFallback.url : preferredCoverURL;
  const canLookup = Boolean(lookupISBN || title.trim().length >= 2);
  const attemptedLookupRef = useRef<string>("");
  const failedURLsRef = useRef<Set<string>>(new Set());

  useEffect(() => {
    failedURLsRef.current.clear();
  }, [lookupKey]);

  useEffect(() => {
    if (coverURL || !canLookup || activeFallback || attemptedLookupRef.current === lookupKey)
      return;

    let cancelled = false;
    const sourceKey = lookupKey;
    attemptedLookupRef.current = sourceKey;
    void getBookCoverByISBN({ title, authors: cleanAuthors, isbn13: lookupISBN })
      .then((fallbackURL) => {
        if (!cancelled && fallbackURL) {
          const optimized = optimizeBookCoverURL(fallbackURL, size);
          setFallback({ sourceKey, url: optimized });
        }
      })
      .catch(() => {
        if (!cancelled) {
          setFallback({ sourceKey, url: undefined });
        }
      });

    return () => {
      cancelled = true;
    };
  }, [activeFallback, cleanAuthors, canLookup, coverURL, lookupISBN, lookupKey, size, title]);

  const handleImageError = (failedURL: string) => {
    const sourceKey = lookupKey;
    failedURLsRef.current.add(failedURL);

    if (!canLookup) {
      setFallback({ sourceKey, url: undefined });
      return;
    }

    setResolvingFallback(true);
    setFallback({ sourceKey, url: undefined });

    void getBookCoverByISBN({ title, authors: cleanAuthors, isbn13: lookupISBN })
      .then((fallbackURL) => {
        const optimized = optimizeBookCoverURL(fallbackURL, size);
        if (!optimized || failedURLsRef.current.has(optimized)) {
          setResolvingFallback(false);
          return;
        }
        setFallback((current) =>
          current?.sourceKey === sourceKey ? { sourceKey, url: optimized } : current,
        );
        setResolvingFallback(false);
      })
      .catch(() => {
        setResolvingFallback(false);
      });
  };

  const pendingMissingLookup = Boolean(!coverURL && canLookup && !activeFallback);
  const isImageLoading =
    Boolean(displayedURL && loadedURL !== displayedURL) ||
    resolvingFallback ||
    pendingMissingLookup;

  return (
    <div
      className={`relative isolate overflow-hidden rounded-xl bg-[#161a22] shadow-md shadow-[#25291f]/10 ${className}`}
    >
      {isImageLoading && (
        <div
          aria-hidden="true"
          className="absolute inset-0 animate-pulse bg-[linear-gradient(120deg,#161a22_25%,#1e2430_50%,#161a22_75%)]"
        />
      )}
      {displayedURL ? (
        <Image
          alt={`Cover of ${title}`}
          className={`object-cover transition-opacity duration-200 ${
            loadedURL === displayedURL ? "opacity-100" : "opacity-0"
          }`}
          decoding="async"
          fill
          loading={size === "detail" ? "eager" : undefined}
          onError={() => handleImageError(displayedURL)}
          onLoad={() => setLoadedURL(displayedURL)}
          referrerPolicy="no-referrer"
          sizes={
            size === "detail"
              ? "(max-width: 640px) 160px, 200px"
              : "(max-width: 640px) 38vw, (max-width: 1024px) 22vw, 180px"
          }
          src={displayedURL}
          unoptimized
        />
      ) : resolvingFallback || pendingMissingLookup ? null : (
        <div
          aria-label={`No cover available for ${title}`}
          className="absolute inset-0 flex flex-col justify-between bg-[linear-gradient(155deg,#71826d_0%,#365744_72%)] p-3 text-[#f5f0df] sm:p-4"
          role="img"
        >
          <span className="text-[0.5rem] font-semibold uppercase tracking-[0.16em] opacity-75 sm:text-[0.58rem] sm:tracking-[0.2em]">
            Scripd · No cover available
          </span>
          <div className="min-h-0">
            <span className="mb-2 block font-serif text-4xl leading-none opacity-90 sm:text-6xl">
              {title.trim().slice(0, 1).toUpperCase() || "?"}
            </span>
            <span className="line-clamp-4 break-words font-serif text-xs font-semibold leading-snug sm:text-sm">
              {title}
            </span>
          </div>
          <span className="h-px w-8 bg-[#d8c68e] sm:w-10" />
        </div>
      )}
    </div>
  );
}

function normalizeISBN13(value?: string): string | undefined {
  const normalized = value?.replace(/[^0-9]/g, "");
  return normalized?.length === 13 ? normalized : undefined;
}

function extractISBN13(coverURL: string): string | undefined {
  return coverURL.match(/\/isbn\/(\d{13})(?:[-/.?]|$)/i)?.[1];
}

export function optimizeBookCoverURL(
  coverURL?: string,
  size: "card" | "detail" = "card",
): string | undefined {
  if (!coverURL) {
    return undefined;
  }

  // 1. Google Books cover optimization: remove edge curl distortion and use zoom=1 on cards or zoom=0 on detail
  if (/books\.google\.com/i.test(coverURL) || /\.googleusercontent\.com/i.test(coverURL)) {
    try {
      const parsed = new URL(coverURL);
      parsed.protocol = "https:";
      parsed.searchParams.delete("edge");
      if (parsed.searchParams.has("zoom")) {
        parsed.searchParams.set("zoom", size === "detail" ? "0" : "1");
      }
      return parsed.toString();
    } catch {
      return coverURL
        .replace(/[?&]edge=curl/gi, "")
        .replace(/zoom=[0-9]+/gi, size === "detail" ? "zoom=0" : "zoom=1");
    }
  }

  // 2. Open Library covers: serve lightweight -M.jpg on grid cards (~3-5x lighter) and -L.jpg on detail pages
  if (/^https?:\/\/covers\.openlibrary\.org\/b\//i.test(coverURL)) {
    const suffix = size === "detail" ? "-L.jpg" : "-M.jpg";
    let upgraded = coverURL.replace(/-[SML]\.jpg(?=[?#]|$)/i, suffix);
    if (!upgraded.includes("default=")) {
      upgraded += (upgraded.includes("?") ? "&" : "?") + "default=false";
    }
    return upgraded;
  }

  // 3. Apple Books CDN covers: serve 400x600bb on grid cards and 600x900bb on detail views
  if (/\.mzstatic\.com\//i.test(coverURL)) {
    const targetSize = size === "detail" ? "/600x900bb$1" : "/400x600bb$1";
    return coverURL.replace(/\/\d+x\d+bb(\.[a-z0-9]+)$/i, targetSize);
  }

  return coverURL;
}
