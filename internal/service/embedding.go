package service

import (
	"hash/fnv"
	"math"
	"regexp"
	"strings"
)

func HashEmbedding(text string, dimensions int) []float64 {
	vector := make([]float64, dimensions)
	terms := embeddingTerms(text)
	if len(terms) == 0 {
		terms = []string{strings.ToLower(text)}
	}
	counts := map[string]float64{}
	for _, term := range terms {
		counts[term]++
	}
	for term, count := range counts {
		hash := fnv.New64a()
		_, _ = hash.Write([]byte(term))
		value := hash.Sum64()
		bucket := int(value % uint64(dimensions))
		sign := 1.0
		if value%2 == 1 {
			sign = -1
		}
		vector[bucket] += sign * (1 + math.Log(count))
	}
	var norm float64
	for _, value := range vector {
		norm += value * value
	}
	norm = math.Sqrt(norm)
	if norm > 0 {
		for i := range vector {
			vector[i] /= norm
		}
	}
	return vector
}

func embeddingTerms(text string) []string {
	re := regexp.MustCompile(`[A-Za-z0-9_]{2,}`)
	matches := re.FindAllString(strings.ToLower(text), -1)
	cjk := regexp.MustCompile(`[\p{Han}]+`).FindAllString(text, -1)
	for _, run := range cjk {
		runes := []rune(run)
		for i := 0; i+1 < len(runes); i++ {
			matches = append(matches, string(runes[i:i+2]))
		}
	}
	return matches
}
