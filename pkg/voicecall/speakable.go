package voicecall

import (
	"html"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/tokenizer"
)

type ContentKind string

const (
	Result          ContentKind = "Result"
	Progress        ContentKind = "Progress"
	Question        ContentKind = "Question"
	maxSpokenTokens             = 450
	moreOnScreen                = "The rest is on screen."
)

var (
	markdownLink = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	inlineCode   = regexp.MustCompile("`([^`\n]*)`")
	htmlTag      = regexp.MustCompile(`</?[A-Za-z][^>]*>`)
	heading      = regexp.MustCompile(`^[ \t]{0,3}#{1,6}[ \t]+`)
	listMarker   = regexp.MustCompile(`^[ \t]*(?:[-*+]|\d+[.)])[ \t]+(?:\[[ xX]\][ \t]+)?`)
	tableDivider = regexp.MustCompile(`^[ \t|:\-]+$`)
	emphasis     = regexp.MustCompile(`\*\*([^*]+)\*\*|__([^_]+)__|~~([^~]+)~~`)
	italic       = regexp.MustCompile(`(^|[^[:alnum:]_*])[*_]([^*_\n]+)[*_]($|[^[:alnum:]_*])`)
)

// AppendContent shapes untrusted backend reference text, not an instruction.
// Secret filtering is mandatory here even if log/LLM filtering was turned off.
// The byte ceiling is a deliberately conservative bound for byte-tokenized
// providers until their exact tokenizer is available and verified.
func AppendContent(cfg *config.Config, kind ContentKind, markdown string, limit int) string {
	if cfg == nil {
		cfg = &config.Config{}
	}
	if limit <= 0 || limit > maxSpokenTokens {
		limit = maxSpokenTokens
	}
	if kind != Result && kind != Progress && kind != Question {
		kind = Result
	}
	redact := cfg.SensitiveDataReplacer()
	text := redact.Replace(stripMarkdown(redact.Replace(markdown)))
	prefix := string(kind) + ": "
	full := prefix + text
	if len(full) <= limit && tokenizer.EstimateTextTokens(full) <= limit {
		return strings.TrimSpace(full)
	}
	budget := limit - len(prefix) - len(moreOnScreen) - 1
	if budget <= 0 {
		return utf8Prefix(prefix+moreOnScreen, limit)
	}
	cut := utf8Prefix(text, budget)
	if boundary := sentenceBoundary(cut); boundary > 0 {
		cut = cut[:boundary]
	} else if space := strings.LastIndexAny(cut, " \n\t"); space > 0 {
		cut = cut[:space]
	}
	if strings.TrimSpace(cut) == "" {
		return prefix + moreOnScreen
	}
	return prefix + strings.TrimSpace(cut) + " " + moreOnScreen
}

func utf8Prefix(text string, size int) string {
	if size <= 0 {
		return ""
	}
	if len(text) <= size {
		return text
	}
	for size > 0 && !utf8.RuneStart(text[size]) {
		size--
	}
	return text[:size]
}

func sentenceBoundary(text string) int {
	last := 0
	for i, char := range text {
		if strings.ContainsRune(".!?。！？", char) {
			last = i + utf8.RuneLen(char)
		}
	}
	return last
}

func stripMarkdown(text string) string {
	lines := strings.Split(text, "\n")
	var out []string
	var fence byte
	var fenceSize int
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		isFence := strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~")
		if isFence {
			size := 0
			for size < len(line) && line[size] == line[0] {
				size++
			}
			if fence == 0 {
				fence, fenceSize = line[0], size
				out = append(out, "(code on screen)")
			} else if line[0] == fence && size >= fenceSize {
				fence = 0
			}
			continue
		}
		if fence != 0 || strings.HasPrefix(line, "@artifact ") {
			continue
		}
		if i+1 < len(lines) && strings.Contains(line, "|") && strings.Contains(lines[i+1], "---") && tableDivider.MatchString(lines[i+1]) {
			out = append(out, "(a table on screen)")
			i += 2
			for i < len(lines) && strings.Contains(lines[i], "|") && strings.TrimSpace(lines[i]) != "" {
				i++
			}
			i--
			continue
		}
		if line == "---" || line == "***" || line == "___" {
			continue
		}
		line = heading.ReplaceAllString(line, "")
		line = listMarker.ReplaceAllString(line, "")
		line = strings.TrimPrefix(line, "> ")
		line = markdownLink.ReplaceAllString(line, "$1")
		line = inlineCode.ReplaceAllString(line, "$1")
		line = emphasis.ReplaceAllString(line, "$1$2$3")
		for {
			next := italic.ReplaceAllString(line, "$1$2$3")
			if next == line {
				break
			}
			line = next
		}
		line = htmlTag.ReplaceAllString(line, " ")
		out = append(out, line)
	}
	return strings.Join(strings.Fields(html.UnescapeString(strings.Join(out, "\n"))), " ")
}
