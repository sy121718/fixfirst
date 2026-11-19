package memory

import (
	"encoding/binary"
	"math"
	"strings"
	"unicode"
)

const (
	featureDimensions = 256
	featureSpace      = "local-feature-v1"
)

// featureVector 是本地字符/词 n-gram 哈希向量：用于相似度排序，
// 不是模型语义 embedding。未来可替换为外部 Embedder，存储格式不变。
func featureVector(text string) []float32 {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return nil
	}
	weights := make([]float32, featureDimensions)
	add := func(token string) {
		if token == "" {
			return
		}
		index := fnv32(token) % featureDimensions
		weights[index] += 1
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

func cosine(a, b []float32) float64 {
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

func encodeVector(vector []float32) []byte {
	if len(vector) == 0 {
		return nil
	}
	data := make([]byte, len(vector)*4)
	for i, value := range vector {
		binary.LittleEndian.PutUint32(data[i*4:], math.Float32bits(value))
	}
	return data
}

func decodeVector(data []byte) []float32 {
	if len(data) == 0 || len(data)%4 != 0 {
		return nil
	}
	vector := make([]float32, len(data)/4)
	for i := range vector {
		vector[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:]))
	}
	return vector
}
