// Package localvec 提供本地特征向量与关键词检索的共享实现。
// 向量来自字符/词 n-gram 哈希，不是模型语义 embedding。
package localvec

import (
	"encoding/binary"
	"math"
	"strings"
	"unicode"
)

const (
	// Dimensions 是本地特征向量维度。
	Dimensions = 256
	// Space 是当前本地特征向量的空间标识。
	Space = "local-feature-v1"
	// SpaceV2 是增加英文字符三元组的独立特征空间。
	SpaceV2 = "local-feature-v2"
)

// Vector 生成文本的本地特征向量并做 L2 归一化。
func Vector(text string) []float32 { return vector(text, false) }

// VectorV2 生成独立的 v2 向量，不改变记忆库使用的 Vector。
func VectorV2(text string) []float32 { return vector(text, true) }

func vector(text string, trigrams bool) []float32 {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return nil
	}
	weights := make([]float32, Dimensions)
	add := func(token string) {
		if token == "" {
			return
		}
		index := fnv32(token) % Dimensions
		weights[index] += 1
	}
	var latin, cjk []rune
	flushLatin := func() {
		if len(latin) > 1 {
			add(string(latin))
		}
		if trigrams {
			for i := 0; i+3 <= len(latin); i++ {
				add("3:" + string(latin[i:i+3]))
			}
		}
		latin = latin[:0]
	}
	flushCJK := func() {
		if len(cjk) == 1 {
			add(string(cjk))
		}
		for i := 0; i+1 < len(cjk); i++ {
			add(string(cjk[i : i+2]))
		}
		cjk = cjk[:0]
	}
	for _, r := range text {
		switch {
		case unicode.IsLetter(r) && r < 128 || unicode.IsDigit(r):
			flushCJK()
			latin = append(latin, r)
		case unicode.Is(unicode.Han, r):
			flushLatin()
			cjk = append(cjk, r)
		default:
			flushLatin()
			flushCJK()
		}
	}
	flushLatin()
	flushCJK()
	var norm float64
	for _, value := range weights {
		norm += float64(value * value)
	}
	if norm == 0 {
		return nil
	}
	norm = math.Sqrt(norm)
	for i := range weights {
		weights[i] = float32(float64(weights[i]) / norm)
	}
	return weights
}

func fnv32(s string) uint32 {
	hash := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		hash ^= uint32(s[i])
		hash *= 16777619
	}
	return hash
}

// Cosine 返回两个向量的余弦相似度。
func Cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		dot += float64(a[i] * b[i])
		normA += float64(a[i] * a[i])
		normB += float64(b[i] * b[i])
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / math.Sqrt(normA*normB)
}

// Encode 把 float32 向量编码为 BLOB。
func Encode(vector []float32) []byte {
	if len(vector) == 0 {
		return nil
	}
	data := make([]byte, len(vector)*4)
	for i, value := range vector {
		binary.LittleEndian.PutUint32(data[i*4:], math.Float32bits(value))
	}
	return data
}

// Decode 把 BLOB 解码为 float32 向量。
func Decode(data []byte) []float32 {
	if len(data) == 0 || len(data)%4 != 0 {
		return nil
	}
	vector := make([]float32, len(data)/4)
	for i := range vector {
		vector[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:]))
	}
	return vector
}

// Terms 把查询拆成拉丁词与中文双字词。
func Terms(query string) []string {
	query = strings.ToLower(query)
	seen := map[string]bool{}
	var terms []string
	add := func(term string) {
		if term == "" || seen[term] {
			return
		}
		seen[term] = true
		terms = append(terms, term)
	}
	var latin, cjk []rune
	flushLatin := func() {
		if len(latin) > 1 {
			add(string(latin))
		}
		latin = latin[:0]
	}
	flushCJK := func() {
		if len(cjk) == 1 {
			add(string(cjk))
		}
		for i := 0; i+1 < len(cjk); i++ {
			add(string(cjk[i : i+2]))
		}
		cjk = cjk[:0]
	}
	for _, r := range query {
		switch {
		case unicode.IsLetter(r) && r < 128 || unicode.IsDigit(r):
			flushCJK()
			latin = append(latin, r)
		case unicode.Is(unicode.Han, r):
			flushLatin()
			cjk = append(cjk, r)
		default:
			flushLatin()
			flushCJK()
		}
	}
	flushLatin()
	flushCJK()
	return terms
}

// Snippet 截取包含关键词的上下文；没有命中时取开头。
func Snippet(text string, terms []string, limit int) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	at := 0
	lower := strings.ToLower(trimmed)
	for _, term := range terms {
		if index := strings.Index(lower, term); index >= 0 {
			at = len([]rune(lower[:index]))
			break
		}
	}
	start := at - limit/3
	if start < 0 {
		start = 0
	}
	end := start + limit
	if end > len(runes) {
		end = len(runes)
	}
	result := string(runes[start:end])
	if start > 0 {
		result = "…" + result
	}
	if end < len(runes) {
		result += "…"
	}
	return result
}
