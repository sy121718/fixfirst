package imbot

import (
	"strings"
	"unicode/utf8"
)

// SplitText 按最大 rune 长度分段长消息，优先在空行或换行处切分。
func SplitText(text string, limit int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if limit <= 0 || utf8.RuneCountInString(text) <= limit {
		return []string{text}
	}
	var chunks []string
	remaining := text
	for utf8.RuneCountInString(remaining) > limit {
		cutByte := runeCutOffset(remaining, limit)
		prefix := remaining[:cutByte]
		splitAt := strings.LastIndex(prefix, "\n\n")
		if splitAt < len(prefix)/3 {
			if lineBreak := strings.LastIndex(prefix, "\n"); lineBreak >= len(prefix)/3 {
				splitAt = lineBreak
			} else {
				splitAt = cutByte
			}
		}
		part := strings.TrimSpace(remaining[:splitAt])
		if part != "" {
			chunks = append(chunks, part)
		}
		remaining = strings.TrimSpace(remaining[splitAt:])
	}
	if remaining != "" {
		chunks = append(chunks, remaining)
	}
	return chunks
}

func runeCutOffset(s string, maxRunes int) int {
	count := 0
	for idx := range s {
		if count == maxRunes {
			return idx
		}
		count++
	}
	return len(s)
}
