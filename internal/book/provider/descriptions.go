package provider

import (
	"html"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/scripd-app/scripd/internal/book"
)

var (
	summaryScriptStylePattern  = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	summaryTagPattern          = regexp.MustCompile(`<[^>]*>`)
	summaryMarkdownLinkPattern = regexp.MustCompile(`\[([^\]]+)\]\((?:https?://|/)[^)]+\)`)
	summaryMarkdownRefPattern  = regexp.MustCompile(`(?m)^\s*\[[^\]]+\]:\s*https?://\S+.*$`)
	summaryParenSuffixPattern  = regexp.MustCompile(`\s*\([^)]*\)\s*`)
	summaryWhitespacePattern   = regexp.MustCompile(`\s+`)
	summaryNonWordPattern      = regexp.MustCompile(`[^a-z0-9]+`)
)

func cleanSummaryText(value string) string {
	value = html.UnescapeString(value)
	value = summaryScriptStylePattern.ReplaceAllString(value, " ")
	value = summaryTagPattern.ReplaceAllString(value, " ")
	value = summaryMarkdownRefPattern.ReplaceAllString(value, " ")
	value = summaryMarkdownLinkPattern.ReplaceAllString(value, "$1")
	value = strings.ReplaceAll(value, "([source][1])", "")
	value = strings.ReplaceAll(value, "**", "")
	value = strings.ReplaceAll(value, "__", "")
	value = summaryWhitespacePattern.ReplaceAllString(value, " ")
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) > 20000 {
		value = string(runes[:20000])
	}
	return value
}

func isUsefulSummary(value string) bool {
	cleaned := strings.TrimSpace(value)
	if utf8.RuneCountInString(cleaned) < 20 {
		return false
	}
	lower := strings.ToLower(cleaned)
	for _, placeholder := range []string{
		"no description available",
		"description unavailable",
		"summary unavailable",
		"overview unavailable",
		"not available",
	} {
		if strings.Contains(lower, placeholder) && utf8.RuneCountInString(cleaned) < 80 {
			return false
		}
	}
	return true
}

func stripTitleSubtitle(title string) string {
	cleaned := strings.TrimSpace(title)
	if idx := strings.IndexAny(cleaned, ":–—"); idx > 0 {
		if candidate := strings.TrimSpace(cleaned[:idx]); candidate != "" {
			cleaned = candidate
		}
	}
	withoutParens := strings.TrimSpace(summaryParenSuffixPattern.ReplaceAllString(cleaned, " "))
	if withoutParens != "" {
		return withoutParens
	}
	return cleaned
}

func normalizeMatchTitle(value string) string {
	cleaned := summaryNonWordPattern.ReplaceAllString(strings.ToLower(value), " ")
	return strings.TrimSpace(summaryWhitespacePattern.ReplaceAllString(cleaned, " "))
}

func titleMatchScore(wanted, got string) bool {
	w := normalizeMatchTitle(wanted)
	g := normalizeMatchTitle(got)
	if w == "" || g == "" {
		return false
	}
	if w == g || similarTitle(w, g) {
		return true
	}
	wBase := normalizeMatchTitle(stripTitleSubtitle(wanted))
	gBase := normalizeMatchTitle(stripTitleSubtitle(got))
	if wBase != "" && gBase != "" && (wBase == gBase || similarTitle(wBase, gBase)) {
		return true
	}
	return false
}

func authorsMatch(wantedAuthors, candidateAuthors []string) bool {
	for _, wanted := range wantedAuthors {
		wNorm := normalizeMatchTitle(wanted)
		if wNorm == "" {
			continue
		}
		wTokens := strings.Fields(wNorm)
		wLast := significantAuthorSurname(wTokens)
		for _, got := range candidateAuthors {
			gNorm := normalizeMatchTitle(got)
			if gNorm == "" {
				continue
			}
			if wNorm == gNorm || strings.Contains(wNorm, gNorm) || strings.Contains(gNorm, wNorm) {
				return true
			}
			gLast := significantAuthorSurname(strings.Fields(gNorm))
			if wLast != "" && wLast == gLast {
				return true
			}
		}
	}
	return false
}

func matchesCandidateBook(lookup book.DescriptionLookup, candidateTitle string, candidateAuthors []string) bool {
	if !titleMatchScore(lookup.Title, candidateTitle) {
		return false
	}
	if len(lookup.Authors) == 0 {
		w := normalizeMatchTitle(lookup.Title)
		g := normalizeMatchTitle(candidateTitle)
		wBase := normalizeMatchTitle(stripTitleSubtitle(lookup.Title))
		gBase := normalizeMatchTitle(stripTitleSubtitle(candidateTitle))
		return w == g || (wBase != "" && wBase == gBase)
	}
	return authorsMatch(lookup.Authors, candidateAuthors)
}

func significantAuthorSurname(tokens []string) string {
	for i := len(tokens) - 1; i >= 0; i-- {
		token := tokens[i]
		if token == "jr" || token == "sr" || token == "ii" || token == "iii" || token == "iv" || token == "phd" {
			continue
		}
		if len(token) >= 3 {
			return token
		}
	}
	return ""
}
