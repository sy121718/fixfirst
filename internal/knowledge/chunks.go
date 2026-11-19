package knowledge

import (
	"strings"
	"unicode/utf8"
)

const (
	// chunkMaxRunes 是单块目标长度（按 rune 计），对中文同样适用。
	chunkMaxRunes = 400
	// chunkMinRunes 是合并短段的阈值，避免产生大量碎片块。
	chunkMinRunes = 60
)

// chunkSpan 是原文中的一段字节区间。
type chunkSpan struct {
	Text  string
	Start int
	End   int
}

// chunkText 把原文切成带字节位置的连续分块。
//
// 切分顺序：先按空行分段；单段过长时按句末标点/换行/空白切成不超过 chunkMaxRunes
// 的小段；最后合并过短相邻块。偏移以字节记，保证能从原文切片还原。
func chunkText(content string) []chunkSpan {
	if strings.TrimSpace(content) == "" {
		return nil
	}
	var pieces []chunkSpan
	for _, para := range splitParagraphs(content) {
		pieces = append(pieces, splitLongSpan(para, content)...)
	}
	return mergeShortChunks(pieces, content)
}

// splitParagraphs 按空行分段；没有空行时整篇作为一段。
func splitParagraphs(content string) []chunkSpan {
	var spans []chunkSpan
	start := 0
	i := 0
	for i < len(content) {
		if content[i] == '\n' {
			// 连续两个换行视为段落边界。
			j := i
			newlines := 0
			for j < len(content) && content[j] == '\n' {
				newlines++
				j++
			}
			if newlines >= 2 {
				if i > start {
					spans = append(spans, chunkSpan{Text: content[start:i], Start: start, End: i})
				}
				start = j
			}
			i = j
			continue
		}
		i++
	}
	if start < len(content) {
		spans = append(spans, chunkSpan{Text: content[start:], Start: start, End: len(content)})
	}
	if len(spans) == 0 {
		spans = append(spans, chunkSpan{Text: content, Start: 0, End: len(content)})
	}
	return spans
}

// splitLongSpan 把超长段按句末标点/换行/空白切成小段；找不到边界时按 rune 硬切。
func splitLongSpan(span chunkSpan, content string) []chunkSpan {
	if utf8.RuneCountInString(span.Text) <= chunkMaxRunes {
		return []chunkSpan{span}
	}
	var out []chunkSpan
	start := span.Start
	runes := 0
	for i := span.Start; i < span.End; {
		r, size := utf8.DecodeRuneInString(content[i:])
		runes++
		i += size
		atBoundary := r == '。' || r == '！' || r == '？' || r == '；' || r == '.' || r == '!' || r == '?' || r == ';' || r == '\n'
		if runes >= chunkMaxRunes || (atBoundary && runes >= chunkMinRunes/2) {
			if i > start {
				out = append(out, chunkSpan{Text: content[start:i], Start: start, End: i})
			}
			start = i
			runes = 0
		}
	}
	if start < span.End {
		out = append(out, chunkSpan{Text: content[start:span.End], Start: start, End: span.End})
	}
	return out
}

// mergeShortChunks 合并过短相邻块，但不超过单块上限。
func mergeShortChunks(spans []chunkSpan, content string) []chunkSpan {
	if len(spans) < 2 {
		return normalizeSpans(spans, content)
	}
	out := make([]chunkSpan, 0, len(spans))
	cur := spans[0]
	for _, next := range spans[1:] {
		if utf8.RuneCountInString(strings.TrimSpace(cur.Text)) < chunkMinRunes &&
			utf8.RuneCountInString(cur.Text)+utf8.RuneCountInString(next.Text) <= chunkMaxRunes {
			cur.Text = content[cur.Start:next.End]
			cur.End = next.End
			continue
		}
		out = append(out, cur)
		cur = next
	}
	out = append(out, cur)
	return normalizeSpans(out, content)
}

// normalizeSpans 把区间收缩到非空白边界并丢弃空块。
func normalizeSpans(spans []chunkSpan, content string) []chunkSpan {
	out := make([]chunkSpan, 0, len(spans))
	for _, span := range spans {
		start, end := span.Start, span.End
		for start < end && isSpaceByte(content[start]) {
			start++
		}
		for end > start && isSpaceByte(content[end-1]) {
			end--
		}
		if start >= end {
			continue
		}
		out = append(out, chunkSpan{Text: content[start:end], Start: start, End: end})
	}
	return out
}

// isSpaceByte 判断 ASCII 空白字节。
func isSpaceByte(b byte) bool {
	return b == ' ' || b == '\n' || b == '\t' || b == '\r'
}
