package native

import (
	"context"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"mygo-seo/internal/contracts"
)

func init() {
	AddFactory(func(Deps) []Workflow {
		return []Workflow{{
			Skill: "avoid-ai-writing",
			Steps: []string{"skill.avoid-ai-writing"},
			Run:   runAvoidAIWriting,
		}}
	})
}

// AIWritingHit 是一条写作模式命中。
type AIWritingHit struct {
	Type       string `json:"type"`
	Text       string `json:"text"`
	Suggestion string `json:"suggestion,omitempty"`
	Weight     int    `json:"weight"`
}

// AIWritingReport 是文本审核结果。
type AIWritingReport struct {
	WordCount int            `json:"wordCount"`
	RawScore  int            `json:"rawScore"`
	Score     int            `json:"score"`
	Hits      []AIWritingHit `json:"hits"`
	Caveats   []string       `json:"caveats"`
}

var aiTier1 = map[string]string{
	"delve": "explore, dig into", "tapestry": "describe the actual complexity",
	"robust": "strong, reliable", "comprehensive": "thorough, complete",
	"cutting-edge": "latest, advanced", "pivotal": "important, key",
	"meticulous": "careful, detailed", "seamless": "smooth, easy",
	"game-changer": "describe what changed", "vibrant": "describe what makes it active",
	"thriving": "growing, active", "bustling": "busy, active",
	"intricate": "complex, detailed", "holistic": "complete, whole",
	"actionable": "practical, concrete", "impactful": "effective, significant",
	"learnings": "lessons, findings", "synergy": "describe the combined effect",
	"interplay": "relationship, connection", "elevate": "improve, raise",
	"unlock": "enable, open up", "underscore": "show, highlight",
}

type aiPattern struct {
	Type       string
	Suggestion string
	Weight     int
	Re         *regexp.Regexp
}

var aiPatterns = []aiPattern{
	{"tier1-phrase", "改成具体动作或证据", 5, regexp.MustCompile(`(?i)\b(delve\s+into|testament\s+to|navigating\s+the|unlock\s+the|elevate\s+your|in\s+today['’]s\s+fast-paced|ever-evolving\s+landscape)\b`)},
	{"chatbot-artifact", "删除对话式套话", 8, regexp.MustCompile(`(?i)\b(as an ai language model|i hope this helps|let me know if you have any questions|great question|certainly[!.]|sure[!.]|here['’]s a breakdown)\b`)},
	{"cutoff-disclaimer", "删除知识截止声明", 10, regexp.MustCompile(`(?i)\b(as of my knowledge cutoff|my training data|i cannot browse|i don['’]t have access to real-time)\b`)},
	{"placeholder", "补全占位符或删除", 8, regexp.MustCompile(`(?i)(\[insert[^\]]*\]|\{\{[^}]+\}\}|\bTODO\b|\blorem ipsum\b)`)},
	{"vague-attribution", "补充来源或删除模糊归因", 5, regexp.MustCompile(`(?i)\b(studies show|experts say|research suggests|many believe|it is widely known)\b`)},
	{"empty-transition", "删除空泛过渡", 3, regexp.MustCompile(`(?i)\b(furthermore|moreover|additionally|in conclusion|to sum up)\b`)},
	{"ai-fingerprint-url", "删除 AI 工具 URL 参数", 6, regexp.MustCompile(`(?i)(utm_source=(chatgpt|claude|perplexity)|ref=(chatgpt|claude))`)},
}

// runAvoidAIWriting 对文本做可复现审核，返回命中与分数；不调用模型。
func runAvoidAIWriting(_ context.Context, in Input) (contracts.Result, error) {
	params, err := in.ParamsMap()
	if err != nil {
		return contracts.Result{}, err
	}
	text, ok := params.String("text")
	if !ok || strings.TrimSpace(text) == "" {
		return contracts.Result{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: "缺少 text 参数"}
	}
	report := AnalyzeAIWriting(text)
	status := contracts.StatusComplete
	if len(report.Hits) > 0 {
		status = contracts.StatusPartial
	}
	return JSON(status, report, report.Caveats)
}

// AnalyzeAIWriting 执行确定性文本检测；分数是启发式，不是作者判定。
func AnalyzeAIWriting(text string) AIWritingReport {
	normalized := strings.Map(func(r rune) rune {
		switch r {
		case '\u200b', '\u200c', '\u200d', '\ufeff', '\u2060':
			return -1
		}
		if unicode.Is(unicode.Cyrillic, r) || unicode.Is(unicode.Greek, r) {
			if swap, ok := lookalike[r]; ok {
				return swap
			}
		}
		return r
	}, text)
	words := countWords(normalized)
	seen := make(map[string]bool)
	var hits []AIWritingHit
	add := func(kind, matched, suggestion string, weight int) {
		key := kind + "\x00" + strings.ToLower(strings.TrimSpace(matched))
		if seen[key] {
			return
		}
		seen[key] = true
		hits = append(hits, AIWritingHit{Type: kind, Text: strings.TrimSpace(matched), Suggestion: suggestion, Weight: weight})
	}
	lower := strings.ToLower(normalized)
	for word, suggestion := range aiTier1 {
		re := regexp.MustCompile(`\b` + regexp.QuoteMeta(word) + `\b`)
		for _, match := range re.FindAllString(lower, -1) {
			add("tier1-vocabulary", match, suggestion, 4)
		}
	}
	for _, pattern := range aiPatterns {
		for _, match := range pattern.Re.FindAllString(normalized, -1) {
			add(pattern.Type, match, pattern.Suggestion, pattern.Weight)
		}
	}
	emDash := strings.Count(normalized, "—")
	if emDash >= 3 {
		add("em-dash-density", "em dash ×"+itoa(emDash), "减少破折号，改用短句", 3)
	}
	smartQuotes := strings.Count(normalized, "“") + strings.Count(normalized, "”")
	if smartQuotes >= 4 && words > 80 {
		add("smart-punctuation", "smart quotes ×"+itoa(smartQuotes), "检查是否来自 AI 排版", 2)
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Weight != hits[j].Weight {
			return hits[i].Weight > hits[j].Weight
		}
		if hits[i].Type != hits[j].Type {
			return hits[i].Type < hits[j].Type
		}
		return hits[i].Text < hits[j].Text
	})
	rawScore := 0
	for _, hit := range hits {
		rawScore += hit.Weight
	}
	score := 0
	if rawScore > 0 {
		normalizedScore := float64(rawScore) * 100 / (float64(rawScore) + math.Log2(float64(maxInt(words, 50))/50+1)*12 + 12)
		score = int(math.Round(math.Min(100, normalizedScore)))
	}
	return AIWritingReport{
		WordCount: words, RawScore: rawScore, Score: score, Hits: hits,
		Caveats: []string{
			"检测结果是可复现的启发式，不是作者身份判定；需人工复核语境。",
			"未覆盖的模式需要继续扩充规则与回归样例。",
		},
	}
}

var lookalike = map[rune]rune{
	'а': 'a', 'е': 'e', 'о': 'o', 'р': 'p', 'с': 'c', 'х': 'x', 'у': 'y',
	'к': 'k', 'м': 'm', 'н': 'h', 'в': 'b', 'т': 't', 'ο': 'o', 'α': 'a',
}

func countWords(text string) int {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	count := 0
	for _, field := range fields {
		if strings.TrimSpace(field) != "" {
			count++
		}
	}
	return count
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits []byte
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
